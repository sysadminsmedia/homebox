package v1

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/hay-kot/httpkit/errchain"
	"github.com/hay-kot/httpkit/server"
	"github.com/rs/zerolog/log"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/internal/web/adapters"
)

const (
	barcodeHTTPTimeoutSec = 10
	schemeHTTPS           = "https"

	// barcodeMaxResponseBytes caps how much of an upstream response is decoded so a
	// misbehaving third-party API cannot drive unbounded allocation.
	barcodeMaxResponseBytes = 4 << 20 // 4 MiB

	// Ent's MaxLen validators count bytes, not Unicode code points.
	discogsEntityStringMaxBytes = 255
	discogsTextValueMaxBytes    = 500
)

// productLookupStatusHeader carries coarse failure codes for the providers that
// could not answer, so a client can tell "no such product" from "lookup
// incomplete". It never names a provider or repeats an upstream error.
const productLookupStatusHeader = "X-Product-Lookup-Status"

const (
	lookupRateLimited   = "rate-limited"
	lookupTimeout       = "timeout"
	lookupUnavailable   = "unavailable"
	lookupNotConfigured = "not-configured"
)

// providerStatusError is a provider's non-success HTTP status.
type providerStatusError struct {
	provider string
	status   int
}

func (e *providerStatusError) Error() string {
	return fmt.Sprintf("%s API returned status code: %d", e.provider, e.status)
}

// classifyLookupError returns the status code to report for a provider error,
// or "" when the error only means the provider does not know the product.
func classifyLookupError(err error) string {
	var statusErr *providerStatusError
	if errors.As(err, &statusErr) {
		switch statusErr.status {
		case http.StatusNotFound:
			return ""
		case http.StatusTooManyRequests:
			return lookupRateLimited
		case http.StatusRequestTimeout, http.StatusGatewayTimeout:
			return lookupTimeout
		}
		return lookupUnavailable
	}
	var netErr net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()) {
		return lookupTimeout
	}
	return lookupUnavailable
}

// barcodeHTTPClient is shared by every barcode lookup so outbound requests reuse a
// single connection pool instead of allocating a client per call.
var barcodeHTTPClient = &http.Client{Timeout: barcodeHTTPTimeoutSec * time.Second}

// discogsDetailLookupTimeout bounds enrichment across all releases returned by
// one search. Keep it replaceable so tests can exercise deadline behavior
// without waiting for the production timeout.
var discogsDetailLookupTimeout = barcodeHTTPTimeoutSec * time.Second

// barcodeImageMaxRedirects caps redirect hops when fetching a product image.
const barcodeImageMaxRedirects = 5

// barcodeImagePolicy is the destination policy for product image fetches. Image
// URLs come from third-party product databases (UPCItemDB lists arbitrary
// retailer URLs), so they are untrusted: block every non-public range.
var barcodeImagePolicy = &config.NotifierConf{
	BlockLocalhost:     true,
	BlockLocalNets:     true,
	BlockBogonNets:     true,
	BlockCloudMetadata: true,
	Dns64Nets:          []string{"64:ff9b::/96", "64:ff9b:1::/48"},
}

// barcodeImageHTTPClient fetches product images. Its dialer resolves each host,
// rejects non-public addresses, and dials the address it validated, so neither
// the initial URL, a redirect hop, nor a DNS-rebinding host can reach internal
// services. Redirects must also stay on HTTPS.
var barcodeImageHTTPClient = newBarcodeImageHTTPClient()

func newBarcodeImageHTTPClient() *http.Client {
	client := &http.Client{
		Timeout: barcodeHTTPTimeoutSec * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= barcodeImageMaxRedirects {
				return fmt.Errorf("stopped after %d redirects", barcodeImageMaxRedirects)
			}
			if req.URL.Scheme != schemeHTTPS {
				return fmt.Errorf("refusing non-HTTPS image redirect to %s", req.URL.Redacted())
			}
			return nil
		},
	}

	if transport, ok := http.DefaultTransport.(*http.Transport); ok {
		guarded := transport.Clone()
		guarded.Proxy = nil
		guarded.DialContext = validate.PolicyDialContext(barcodeImagePolicy)
		client.Transport = guarded
	}

	return client
}

// decodeBarcodeResponse streams the response body into v. Decoding directly off the
// body avoids materializing the whole payload before parsing it.
func decodeBarcodeResponse(body io.Reader, v any) error {
	return json.NewDecoder(io.LimitReader(body, barcodeMaxResponseBytes)).Decode(v)
}

// flexibleString is a string that can be unmarshaled from either a JSON
// string or a JSON number. upcitemdb.com sometimes returns price fields
// (e.g. list_price, shipping) as numbers rather than strings, which would
// otherwise cause json.Unmarshal to fail on a plain string field.
type flexibleString string

// UnmarshalJSON accepts a JSON string, number, or null and stores the result
// as a Go string. Composite tokens (objects and arrays) are rejected so that
// unexpected shapes surface as clear errors instead of being silently stored
// as their raw representation.
func (f *flexibleString) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		*f = ""
		return nil
	}

	switch c := trimmed[0]; {
	case c == '"':
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		*f = flexibleString(s)
		return nil
	case c == 'n':
		if string(trimmed) != "null" {
			return fmt.Errorf("flexibleString: unexpected token %q", string(trimmed))
		}
		*f = ""
		return nil
	case c == '-' || (c >= '0' && c <= '9'):
		// Validate the token is a well-formed JSON number, then store its literal form.
		var n json.Number
		if err := json.Unmarshal(trimmed, &n); err != nil {
			return err
		}
		*f = flexibleString(n.String())
		return nil
	default:
		return fmt.Errorf("flexibleString: cannot unmarshal %s into string", string(trimmed))
	}
}

type UPCITEMDBResponse struct {
	Code   string `json:"code"`
	Total  int    `json:"total"`
	Offset int    `json:"offset"`
	Items  []struct {
		Ean                  string   `json:"ean"`
		Title                string   `json:"title"`
		Description          string   `json:"description"`
		Upc                  string   `json:"upc"`
		Brand                string   `json:"brand"`
		Model                string   `json:"model"`
		Color                string   `json:"color"`
		Size                 string   `json:"size"`
		Dimension            string   `json:"dimension"`
		Weight               string   `json:"weight"`
		Category             string   `json:"category"`
		LowestRecordedPrice  float64  `json:"lowest_recorded_price"`
		HighestRecordedPrice float64  `json:"highest_recorded_price"`
		Images               []string `json:"images"`
		Offers               []struct {
			Merchant     string         `json:"merchant"`
			Domain       string         `json:"domain"`
			Title        string         `json:"title"`
			Currency     string         `json:"currency"`
			ListPrice    flexibleString `json:"list_price"`
			Price        float64        `json:"price"`
			Shipping     flexibleString `json:"shipping"`
			Condition    string         `json:"condition"`
			Availability string         `json:"availability"`
			Link         string         `json:"link"`
			UpdatedT     int            `json:"updated_t"`
		} `json:"offers"`
		Asin string `json:"asin"`
		Elid string `json:"elid"`
	} `json:"items"`
}

type OpenFactsResponse struct {
	Code    string           `json:"code"`
	Status  int              `json:"status"`
	Product openFactsProduct `json:"product"`
}

// Open Food Facts, Open Beauty Facts, and Open Products Facts share the same
// product response shape and API path, so one mapper can safely serve all three.
type openFactsProduct struct {
	ProductName   string `json:"product_name"`
	Brands        string `json:"brands"`
	Categories    string `json:"categories"`
	ImageFrontURL string `json:"image_front_url"`
	ImageURL      string `json:"image_url"`
	Quantity      string `json:"quantity"`
	GenericName   string `json:"generic_name"`
}

type openFactsSource struct {
	Name    string
	BaseURL string
}

var openFactsSources = []openFactsSource{
	{Name: "openfoodfacts.org", BaseURL: "https://world.openfoodfacts.org"},
	{Name: "openbeautyfacts.org", BaseURL: "https://world.openbeautyfacts.org"},
	{Name: "openproductsfacts.org", BaseURL: "https://world.openproductsfacts.org"},
}

type BARCODESPIDER_COMResponse struct {
	ItemResponse struct {
		Code    int    `json:"code"`
		Status  string `json:"status"`
		Message string `json:"message"`
	} `json:"item_response"`
	ItemAttributes struct {
		Title          string `json:"title"`
		Upc            string `json:"upc"`
		Ean            string `json:"ean"`
		ParentCategory string `json:"parent_category"`
		Category       string `json:"category"`
		Brand          string `json:"brand"`
		Model          string `json:"model"`
		Mpn            string `json:"mpn"`
		Manufacturer   string `json:"manufacturer"`
		Publisher      string `json:"publisher"`
		Asin           string `json:"asin"`
		Color          string `json:"color"`
		Size           string `json:"size"`
		Weight         string `json:"weight"`
		Image          string `json:"image"`
		IsAdult        string `json:"is_adult"`
		Description    string `json:"description"`
	} `json:"item_attributes"`
	Stores []struct {
		StoreName string `json:"store_name"`
		Title     string `json:"title"`
		Image     string `json:"image"`
		Price     string `json:"price"`
		Currency  string `json:"currency"`
		Link      string `json:"link"`
		Updated   string `json:"updated"`
	} `json:"Stores"`
}

type DiscogsSearchResponse struct {
	Results []struct {
		ID         int            `json:"id"`
		Title      string         `json:"title"`
		Country    string         `json:"country"`
		Year       flexibleString `json:"year"`
		Format     []string       `json:"format"`
		Label      []string       `json:"label"`
		CatalogNo  string         `json:"catno"`
		Genre      []string       `json:"genre"`
		Style      []string       `json:"style"`
		CoverImage string         `json:"cover_image"`
	} `json:"results"`
}

type DiscogsReleaseResponse struct {
	ID       int      `json:"id"`
	MasterID int      `json:"master_id"`
	Country  string   `json:"country"`
	Released string   `json:"released"`
	Notes    string   `json:"notes"`
	Genres   []string `json:"genres"`
	Styles   []string `json:"styles"`
	Labels   []struct {
		Name  string `json:"name"`
		CatNo string `json:"catno"`
	} `json:"labels"`
	Formats []struct {
		Name         string   `json:"name"`
		Qty          string   `json:"qty"`
		Text         string   `json:"text"`
		Descriptions []string `json:"descriptions"`
	} `json:"formats"`
	Companies []struct {
		Name           string `json:"name"`
		EntityTypeName string `json:"entity_type_name"`
	} `json:"companies"`
	Identifiers []struct {
		Type        string `json:"type"`
		Value       string `json:"value"`
		Description string `json:"description"`
	} `json:"identifiers"`
	Tracklist []discogsTrack `json:"tracklist"`
}

type discogsTrack struct {
	Position  string         `json:"position"`
	Title     string         `json:"title"`
	Duration  string         `json:"duration"`
	Type      string         `json:"type_"`
	SubTracks []discogsTrack `json:"sub_tracks"`
}

func lookupUPCItemDB(iEan string) ([]repo.BarcodeProduct, error) {
	resp, err := barcodeHTTPClient.Get("https://api.upcitemdb.com/prod/trial/lookup?upc=" + url.QueryEscape(iEan))
	if err != nil {
		return nil, err
	}

	defer func() {
		_ = resp.Body.Close()
	}()

	if resp.StatusCode != http.StatusOK {
		return nil, &providerStatusError{provider: "upcitemdb", status: resp.StatusCode}
	}

	var result UPCITEMDBResponse
	if err := decodeBarcodeResponse(resp.Body, &result); err != nil {
		log.Error().Msg("Can not unmarshal JSON from upcitemdb.com")
		return nil, err
	}

	res := make([]repo.BarcodeProduct, 0, len(result.Items))

	for _, it := range result.Items {
		var p repo.BarcodeProduct
		p.SearchEngineName = "upcitemdb.com"
		p.Barcode = iEan

		p.Item.Description = it.Description
		p.Item.Name = it.Title
		p.Manufacturer = it.Brand
		p.ModelNumber = it.Model
		if len(it.Images) != 0 {
			p.ImageURL = it.Images[0]
		}

		res = append(res, p)
	}

	return res, nil
}

func lookupBarcodespider(tokenAPI string, iEan string) ([]repo.BarcodeProduct, error) {
	if len(tokenAPI) == 0 {
		return nil, errors.New("no api token configured for barcodespider. " +
			"Please define the api token in environment variable HBOX_BARCODE_TOKEN_BARCODESPIDER")
	}

	req, err := http.NewRequest(
		"GET", "https://api.barcodespider.com/v1/lookup?upc="+url.QueryEscape(iEan), nil)

	if err != nil {
		return nil, err
	}

	req.Header.Add("token", tokenAPI)

	resp, err := barcodeHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}

	defer func() {
		_ = resp.Body.Close()
	}()

	if resp.StatusCode != http.StatusOK {
		return nil, &providerStatusError{provider: "barcodespider", status: resp.StatusCode}
	}

	var result BARCODESPIDER_COMResponse
	if err := decodeBarcodeResponse(resp.Body, &result); err != nil {
		log.Error().Msg("Can not unmarshal JSON from barcodespider.com")
		return nil, err
	}

	var p repo.BarcodeProduct
	p.Barcode = iEan
	p.SearchEngineName = "barcodespider.com"
	p.Item.Name = result.ItemAttributes.Title
	p.Item.Description = result.ItemAttributes.Description
	p.Manufacturer = result.ItemAttributes.Brand
	p.ModelNumber = result.ItemAttributes.Model
	p.ImageURL = result.ItemAttributes.Image

	return []repo.BarcodeProduct{p}, nil
}

func lookupDiscogs(ctx context.Context, tokenAPI string, iEan string) ([]repo.BarcodeProduct, error) {
	if strings.TrimSpace(tokenAPI) == "" {
		return nil, errors.New("no Discogs API token configured; set HBOX_BARCODE_TOKEN_DISCOGS")
	}

	endpoint := "https://api.discogs.com/database/search?type=release&format=vinyl&per_page=10&barcode=" + url.QueryEscape(iEan)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Discogs token="+sanitizeHeader(strings.TrimSpace(tokenAPI)))
	req.Header.Set("User-Agent", "Homebox-Discogs-Barcode/1.0 (+https://github.com/sysadminsmedia/homebox)")

	resp, err := barcodeHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, &providerStatusError{provider: "discogs", status: resp.StatusCode}
	}

	var result DiscogsSearchResponse
	if err := decodeBarcodeResponse(resp.Body, &result); err != nil {
		return nil, err
	}

	detailCtx, cancelDetails := context.WithTimeout(ctx, discogsDetailLookupTimeout)
	defer cancelDetails()

	products := make([]repo.BarcodeProduct, 0, len(result.Results))
	for _, release := range result.Results {
		if release.ID <= 0 || strings.TrimSpace(release.Title) == "" {
			continue
		}

		var p repo.BarcodeProduct
		p.SearchEngineName = "discogs.com"
		p.Barcode = iEan
		p.Item.Name = truncateUTF8(release.Title, discogsEntityStringMaxBytes)
		p.ImageURL = release.CoverImage

		discogsURL := "https://www.discogs.com/release/" + fmt.Sprint(release.ID)
		p.Item.Description = "[Data provided by Discogs.](" + discogsURL + ")"

		var details DiscogsReleaseResponse
		var detailErr error
		if detailCtx.Err() == nil {
			details, detailErr = lookupDiscogsRelease(detailCtx, tokenAPI, release.ID)
		} else {
			detailErr = detailCtx.Err()
		}
		if detailErr != nil {
			log.Warn().Err(detailErr).Int("release_id", release.ID).Msg("Discogs release details unavailable; using search result")
			p.Manufacturer = strings.Join(release.Label, ", ")
			p.ModelNumber = release.CatalogNo
			p.Fields = discogsFallbackFields(release.ID, iEan, string(release.Year), release.Country, release.Format, release.Genre, release.Style, discogsURL)
		} else {
			p.Manufacturer, p.ModelNumber = discogsLabelAndCatalog(details)
			p.Fields = discogsReleaseFields(details, iEan, discogsURL)
		}
		p.Manufacturer = truncateUTF8(p.Manufacturer, discogsEntityStringMaxBytes)
		p.ModelNumber = truncateUTF8(p.ModelNumber, discogsEntityStringMaxBytes)
		products = append(products, p)
	}

	return products, nil
}

func lookupDiscogsRelease(ctx context.Context, tokenAPI string, releaseID int) (DiscogsReleaseResponse, error) {
	endpoint := "https://api.discogs.com/releases/" + fmt.Sprint(releaseID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return DiscogsReleaseResponse{}, err
	}
	req.Header.Set("Authorization", "Discogs token="+sanitizeHeader(strings.TrimSpace(tokenAPI)))
	req.Header.Set("User-Agent", "Homebox-Discogs-Barcode/1.0 (+https://github.com/sysadminsmedia/homebox)")

	resp, err := barcodeHTTPClient.Do(req)
	if err != nil {
		return DiscogsReleaseResponse{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return DiscogsReleaseResponse{}, fmt.Errorf("discogs release API returned status code: %d", resp.StatusCode)
	}

	var result DiscogsReleaseResponse
	if err := decodeBarcodeResponse(resp.Body, &result); err != nil {
		return DiscogsReleaseResponse{}, err
	}
	if result.ID != releaseID {
		return DiscogsReleaseResponse{}, fmt.Errorf("discogs release response %d does not match requested ID %d", result.ID, releaseID)
	}
	return result, nil
}

func discogsTextField(name, value string) repo.EntityFieldData {
	return repo.EntityFieldData{
		Type:      "text",
		Name:      truncateUTF8(name, discogsEntityStringMaxBytes),
		TextValue: truncateUTF8(strings.TrimSpace(value), discogsTextValueMaxBytes),
	}
}

func truncateUTF8(value string, maxBytes int) string {
	if len(value) <= maxBytes {
		return value
	}
	const suffix = "..."
	limit := maxBytes - len(suffix)
	for limit > 0 && !utf8.ValidString(value[:limit]) {
		limit--
	}
	return value[:limit] + suffix
}

func appendDiscogsField(fields []repo.EntityFieldData, name, value string) []repo.EntityFieldData {
	if strings.TrimSpace(value) == "" {
		return fields
	}
	return append(fields, discogsTextField(name, value))
}

func discogsFallbackFields(releaseID int, barcode, year, country string, format, genre, style []string, discogsURL string) []repo.EntityFieldData {
	fields := make([]repo.EntityFieldData, 0, 8)
	fields = appendDiscogsField(fields, "Discogs Release ID", fmt.Sprint(releaseID))
	fields = appendDiscogsField(fields, "Discogs URL", discogsURL)
	fields = appendDiscogsField(fields, "Release Year", year)
	fields = appendDiscogsField(fields, "Country", country)
	fields = appendDiscogsField(fields, "Format", strings.Join(format, "; "))
	fields = appendDiscogsField(fields, "Genre", strings.Join(genre, "; "))
	fields = appendDiscogsField(fields, "Style", strings.Join(style, "; "))
	fields = appendDiscogsField(fields, "Barcode", barcode)
	return fields
}

func discogsLabelAndCatalog(release DiscogsReleaseResponse) (string, string) {
	labels := make([]string, 0, len(release.Labels))
	catalog := ""
	for _, label := range release.Labels {
		if strings.TrimSpace(label.Name) != "" && !containsString(labels, label.Name) {
			labels = append(labels, label.Name)
		}
		if catalog == "" {
			catalog = strings.TrimSpace(label.CatNo)
		}
	}
	return strings.Join(labels, ", "), catalog
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func discogsFormat(release DiscogsReleaseResponse) string {
	parts := make([]string, 0, len(release.Formats))
	for _, format := range release.Formats {
		values := make([]string, 0, 3+len(format.Descriptions))
		if strings.TrimSpace(format.Qty) != "" {
			values = append(values, format.Qty+" x")
		}
		values = append(values, format.Name)
		values = append(values, format.Descriptions...)
		if strings.TrimSpace(format.Text) != "" {
			values = append(values, format.Text)
		}
		parts = append(parts, strings.Join(values, ", "))
	}
	return strings.Join(parts, "; ")
}

func discogsReleaseFields(release DiscogsReleaseResponse, barcode, discogsURL string) []repo.EntityFieldData {
	fields := make([]repo.EntityFieldData, 0, 16+len(release.Identifiers))
	fields = appendDiscogsField(fields, "Discogs Release ID", fmt.Sprint(release.ID))
	if release.MasterID != 0 {
		fields = appendDiscogsField(fields, "Discogs Master ID", fmt.Sprint(release.MasterID))
	}
	fields = appendDiscogsField(fields, "Discogs URL", discogsURL)
	fields = appendDiscogsField(fields, "Release Date", release.Released)
	fields = appendDiscogsField(fields, "Country", release.Country)
	fields = appendDiscogsField(fields, "Format", discogsFormat(release))
	fields = appendDiscogsField(fields, "Genre", strings.Join(release.Genres, "; "))
	fields = appendDiscogsField(fields, "Style", strings.Join(release.Styles, "; "))
	fields = appendDiscogsField(fields, "Barcode", barcode)

	for _, company := range release.Companies {
		if company.EntityTypeName == "Pressed By" {
			fields = appendDiscogsField(fields, "Pressed By", company.Name)
		}
	}
	for _, identifier := range release.Identifiers {
		name := strings.TrimSpace(identifier.Type)
		if name == "" || strings.EqualFold(name, "Barcode") {
			continue
		}
		if description := strings.TrimSpace(identifier.Description); description != "" {
			name += " (" + description + ")"
		}
		fields = appendDiscogsField(fields, name, identifier.Value)
	}
	fields = appendDiscogsField(fields, "Tracklist", discogsTracklistText(release.Tracklist))
	fields = appendDiscogsField(fields, "Edition Notes", release.Notes)
	return fields
}

func discogsTracklistText(tracklist []discogsTrack) string {
	return strings.Join(appendDiscogsTracks(make([]string, 0, len(tracklist)), tracklist), "; ")
}

func appendDiscogsTracks(entries []string, tracks []discogsTrack) []string {
	for _, track := range tracks {
		if title := strings.TrimSpace(track.Title); track.Type == "track" && title != "" {
			parts := []string{strings.TrimSpace(track.Position), title, strings.TrimSpace(track.Duration)}
			parts = slices.DeleteFunc(parts, func(part string) bool { return part == "" })
			entries = append(entries, strings.Join(parts, " — "))
		}
		entries = appendDiscogsTracks(entries, track.SubTracks)
	}
	return entries
}

// sanitizeHeader removes control characters that could cause HTTP header injection.
func sanitizeHeader(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7F {
			return -1
		}
		return r
	}, s)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			return value
		}
	}
	return ""
}

var openFactsAllowedImageDomains = []string{
	"openfoodfacts.org",
	"openbeautyfacts.org",
	"openproductsfacts.org",
}

func isAllowedOpenFactsImageHost(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))

	for _, domain := range openFactsAllowedImageDomains {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return true
		}
	}

	return false
}

func normalizeOpenFactsImageURL(imageURL string) string {
	imageURL = strings.TrimSpace(imageURL)
	if imageURL == "" {
		return ""
	}

	u, err := url.Parse(imageURL)
	if err != nil || u.Hostname() == "" || u.User != nil {
		return ""
	}

	switch u.Scheme {
	case "http":
		u.Scheme = schemeHTTPS
	case schemeHTTPS:
	default:
		return ""
	}

	if !isAllowedOpenFactsImageHost(u.Hostname()) {
		return ""
	}

	return u.String()
}

func buildOpenFactsBarcodeProduct(sourceName string, iEan string, product openFactsProduct) (repo.BarcodeProduct, bool) {
	name := firstNonEmpty(product.ProductName, product.GenericName, product.Brands)
	if name == "" {
		return repo.BarcodeProduct{}, false
	}

	var p repo.BarcodeProduct
	p.Barcode = iEan
	p.SearchEngineName = sourceName
	p.Item.Name = name
	p.Manufacturer = product.Brands

	descriptionSources := [...]string{product.GenericName, product.Categories, product.Quantity}
	descriptionParts := make([]string, 0, len(descriptionSources))
	for _, value := range descriptionSources {
		value = strings.TrimSpace(value)
		if value != "" && value != name {
			descriptionParts = append(descriptionParts, value)
		}
	}
	p.Item.Description = strings.Join(descriptionParts, " | ")

	p.ImageURL = normalizeOpenFactsImageURL(firstNonEmpty(product.ImageFrontURL, product.ImageURL))

	return p, true
}

func lookupOpenFacts(contact string, source openFactsSource, iEan string) ([]repo.BarcodeProduct, error) {
	req, err := http.NewRequest(
		"GET", strings.TrimRight(source.BaseURL, "/")+"/api/v2/product/"+url.PathEscape(iEan)+".json", nil)
	if err != nil {
		return nil, err
	}
	userAgent := "Homebox/1.0 (https://github.com/sysadminsmedia/homebox)"
	safeContact := sanitizeHeader(strings.TrimSpace(contact))
	if len(safeContact) > 0 {
		userAgent = "Homebox/1.0 (contact: " + safeContact + ")"
	}
	req.Header.Set("User-Agent", userAgent)

	resp, err := barcodeHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}

	defer func() {
		_ = resp.Body.Close()
	}()

	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, &providerStatusError{provider: source.Name, status: resp.StatusCode}
	}

	var result OpenFactsResponse
	if err := decodeBarcodeResponse(resp.Body, &result); err != nil {
		log.Error().Msg("Can not unmarshal " + source.Name + " JSON")
		return nil, err
	}

	if result.Status == 0 {
		return nil, nil
	}

	p, ok := buildOpenFactsBarcodeProduct(source.Name, iEan, result.Product)
	if !ok {
		return nil, nil
	}

	return []repo.BarcodeProduct{p}, nil
}

// fetchImageBase64 fetches an image from the given HTTPS URL and returns it as a base64-encoded data URI.
func fetchImageBase64(ctx context.Context, imageURL string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, imageURL, nil)
	if err != nil {
		return "", err
	}
	res, err := barcodeImageHTTPClient.Do(req)
	if err != nil {
		return "", err
	}
	defer func() {
		_ = res.Body.Close()
	}()

	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("image fetch returned status %d", res.StatusCode)
	}

	contentType := res.Header.Get("Content-Type")
	if !strings.HasPrefix(contentType, "image/") {
		return "", fmt.Errorf("non-image content type: %s", contentType)
	}

	limitedReader := io.LimitReader(res.Body, 8*1024*1024)
	raw, err := io.ReadAll(limitedReader)
	if err != nil {
		return "", err
	}

	mimeType := http.DetectContentType(raw)
	var prefix string
	switch mimeType {
	case "image/jpeg":
		prefix = "data:image/jpeg;base64,"
	case "image/png":
		prefix = "data:image/png;base64,"
	default:
		return "", fmt.Errorf("unsupported image type: %s", mimeType)
	}

	// Encode straight into a single buffer sized for prefix+payload so the data URI
	// is built without an intermediate base64 string and a second concat.
	out := make([]byte, len(prefix)+base64.StdEncoding.EncodedLen(len(raw)))
	copy(out, prefix)
	base64.StdEncoding.Encode(out[len(prefix):], raw)

	return string(out), nil
}

// enrichBarcodeImages uses one budget for all covers so slow image hosts do
// not delay the available product metadata by a separate timeout per image.
func enrichBarcodeImages(ctx context.Context, products []repo.BarcodeProduct) {
	ctx, cancel := context.WithTimeout(ctx, barcodeHTTPTimeoutSec*time.Second)
	defer cancel()

	for i := range products {
		if ctx.Err() != nil {
			return
		}

		p := &products[i]

		if len(p.ImageURL) == 0 {
			continue
		}

		// Validate URL is HTTPS
		u, err := url.Parse(p.ImageURL)
		if err != nil || u.Scheme != schemeHTTPS {
			log.Warn().Msg("Skipping non-HTTPS image URL: " + p.ImageURL)
			continue
		}

		base64Img, err := fetchImageBase64(ctx, p.ImageURL)
		if err != nil {
			log.Warn().Msg("Cannot fetch image for URL: " + p.ImageURL + ": " + err.Error())
			continue
		}
		p.ImageBase64 = base64Img
	}
}

// parseProviderList splits the providers parameter, dropping blanks and repeats.
func parseProviderList(raw string) []string {
	names := []string{}
	for _, name := range strings.Split(raw, ",") {
		name = strings.TrimSpace(name)
		if name != "" && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

// selectLookups returns the lookups named in requested, in that order.
func selectLookups[T any](lookups []T, requested []string, name func(T) string) []T {
	selected := make([]T, 0, len(requested))
	for _, want := range requested {
		if i := slices.IndexFunc(lookups, func(l T) bool { return name(l) == want }); i >= 0 {
			selected = append(selected, lookups[i])
		}
	}
	return selected
}

// HandleProductSearchFromBarcode godoc
//
//	@Summary	Search EAN from Barcode
//	@Tags		Items
//	@Produce	json
//	@Param		productEAN		query		string	true	"barcode to be searched"
//	@Param		providers		query		string	false	"comma-separated ordered subset of providers to query; omit for all configured providers"
//	@Param		includeImages	query		string	false	"set to false to skip downloading product images"
//	@Success	200				{object}	[]repo.BarcodeProduct
//	@Router		/v1/products/search-from-barcode [GET]
//	@Security	Bearer
func (ctrl *V1Controller) HandleProductSearchFromBarcode(conf config.BarcodeAPIConf) errchain.HandlerFunc {
	type query struct {
		// 80 characters is the longest non-2D barcode length (GS1-128)
		EAN string `schema:"productEAN" validate:"required,max=80"`
		// Providers is a comma-separated, ordered subset of provider names. When
		// the parameter is absent every configured provider is queried.
		Providers string `schema:"providers" validate:"max=500"`
		// IncludeImages set to "false" skips downloading product images.
		IncludeImages string `schema:"includeImages"`
	}

	return func(w http.ResponseWriter, r *http.Request) error {
		q, err := adapters.DecodeQuery[query](r)
		if err != nil {
			return err
		}

		log.Info().Msg("Processing barcode lookup request on: " + q.EAN)
		// A provider timeout must not consume the server's write deadline and
		// prevent already available results from reaching the client.
		allowSlowResponse(w, r)

		// www.ean-search.org/: not free

		// Example code: dewalt 5035048748428
		type lookup struct {
			name string
			run  func() ([]repo.BarcodeProduct, error)
		}
		lookups := []lookup{{
			name: "upcitemdb.com",
			run:  func() ([]repo.BarcodeProduct, error) { return lookupUPCItemDB(q.EAN) },
		}}

		if conf.TokenBarcodespider != "" {
			lookups = append(lookups, lookup{
				name: "barcodespider.com",
				run: func() ([]repo.BarcodeProduct, error) {
					return lookupBarcodespider(conf.TokenBarcodespider, q.EAN)
				},
			})
		}

		if conf.TokenDiscogs != "" {
			lookups = append(lookups, lookup{
				name: "discogs.com",
				run: func() ([]repo.BarcodeProduct, error) {
					return lookupDiscogs(r.Context(), conf.TokenDiscogs, q.EAN)
				},
			})
		}

		for _, source := range openFactsSources {
			lookups = append(lookups, lookup{
				name: source.Name,
				run: func() ([]repo.BarcodeProduct, error) {
					return lookupOpenFacts(conf.OpenFoodFactsContact, source, q.EAN)
				},
			})
		}

		failures := []string{}
		if r.URL.Query().Has("providers") {
			requested := parseProviderList(q.Providers)
			if slices.ContainsFunc(requested, func(name string) bool {
				return (name == "barcodespider.com" && conf.TokenBarcodespider == "") ||
					(name == "discogs.com" && conf.TokenDiscogs == "")
			}) {
				failures = append(failures, lookupNotConfigured)
			}
			// Only ever narrow to what was asked for: an empty or unknown list
			// contacts nobody rather than falling back to every provider.
			lookups = selectLookups(lookups, requested, func(l lookup) string { return l.name })
		}

		results := make([][]repo.BarcodeProduct, len(lookups))
		errs := make([]error, len(lookups))
		var wg sync.WaitGroup
		for i, lookup := range lookups {
			wg.Add(1)
			go func() {
				defer wg.Done()
				ps, err := lookup.run()
				if err != nil {
					log.Error().Msg("Can not retrieve product from " + lookup.name + ": " + err.Error())
					errs[i] = err
				}
				results[i] = ps
			}()
		}
		wg.Wait()

		products := make([]repo.BarcodeProduct, 0, len(results))
		for _, result := range results {
			products = append(products, result...)
		}

		if q.IncludeImages != "false" {
			enrichBarcodeImages(r.Context(), products)
		}

		for _, err := range errs {
			if err != nil {
				if code := classifyLookupError(err); code != "" {
					failures = append(failures, code)
				}
			}
		}
		if len(failures) != 0 {
			slices.Sort(failures)
			w.Header().Set(productLookupStatusHeader, strings.Join(slices.Compact(failures), ","))
		}

		if len(products) != 0 {
			return server.JSON(w, http.StatusOK, products)
		}

		return server.JSON(w, http.StatusNoContent, nil)
	}
}
