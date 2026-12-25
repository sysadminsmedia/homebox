package v1

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const upcHost = "api.upcitemdb.com"

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestBarcodeSearchReturnsAvailableProviderResults(t *testing.T) {
	originalClient := barcodeHTTPClient
	started := make(chan string, 1+len(openFactsSources))
	release := make(chan struct{})
	barcodeHTTPClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		started <- r.URL.Host
		<-release

		status := http.StatusNotFound
		body := ""
		if r.URL.Host == upcHost {
			status = http.StatusOK
			body = `{"code":"OK","items":[{"ean":"1234567890123","title":"Available product"}]}`
		}
		return &http.Response{
			StatusCode: status,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(body)),
			Request:    r,
		}, nil
	})}
	t.Cleanup(func() { barcodeHTTPClient = originalClient })

	handler := (&V1Controller{}).HandleProductSearchFromBarcode(config.BarcodeAPIConf{})
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := handler(w, r); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
	}))
	server.Config.WriteTimeout = 50 * time.Millisecond
	server.Start()
	t.Cleanup(server.Close)

	type response struct {
		status int
		body   []byte
		err    error
	}
	responseCh := make(chan response, 1)
	go func() {
		resp, err := server.Client().Get(server.URL + "/?productEAN=1234567890123")
		if err != nil {
			responseCh <- response{err: err}
			return
		}
		defer func() { _ = resp.Body.Close() }()
		body, err := io.ReadAll(resp.Body)
		responseCh <- response{status: resp.StatusCode, body: body, err: err}
	}()

	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	for count := 0; count < cap(started); count++ {
		select {
		case <-started:
		case <-timer.C:
			close(release)
			<-responseCh
			t.Fatalf("only %d of %d barcode providers started before the first response", count, cap(started))
		}
	}

	time.Sleep(75 * time.Millisecond)
	close(release)
	result := <-responseCh
	if result.err != nil {
		t.Fatalf("barcode search failed after a provider delay: %v", result.err)
	}
	if result.status != http.StatusOK {
		t.Fatalf("expected status 200, got %d", result.status)
	}

	var products []repo.BarcodeProduct
	if err := json.Unmarshal(result.body, &products); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(products) != 1 || products[0].Item.Name != "Available product" {
		t.Fatalf("unexpected products: %+v", products)
	}
}

func TestUPCITEMDBResponseUnmarshalNumericListPrice(t *testing.T) {
	body := []byte(`{
		"code": "OK",
		"total": 1,
		"offset": 0,
		"items": [{
			"title": "Example",
			"offers": [{
				"merchant": "ExampleStore",
				"list_price": 19.99,
				"price": 14.5,
				"shipping": 4.25
			}]
		}]
	}`)

	var result UPCITEMDBResponse
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("unexpected unmarshal error: %v", err)
	}

	if len(result.Items) != 1 || len(result.Items[0].Offers) != 1 {
		t.Fatalf("expected one item with one offer, got items=%d", len(result.Items))
	}

	offer := result.Items[0].Offers[0]
	if offer.ListPrice != "19.99" {
		t.Fatalf("expected list_price %q, got %q", "19.99", offer.ListPrice)
	}
	if offer.Shipping != "4.25" {
		t.Fatalf("expected shipping %q, got %q", "4.25", offer.Shipping)
	}
}

func TestUPCITEMDBResponseUnmarshalStringListPrice(t *testing.T) {
	body := []byte(`{
		"items": [{
			"offers": [{
				"list_price": "19.99",
				"shipping": "Free"
			}]
		}]
	}`)

	var result UPCITEMDBResponse
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("unexpected unmarshal error: %v", err)
	}

	if len(result.Items) == 0 || len(result.Items[0].Offers) == 0 {
		t.Fatalf("expected at least one item with one offer, got items=%d", len(result.Items))
	}

	offer := result.Items[0].Offers[0]
	if offer.ListPrice != "19.99" {
		t.Fatalf("expected list_price %q, got %q", "19.99", offer.ListPrice)
	}
	if offer.Shipping != "Free" {
		t.Fatalf("expected shipping %q, got %q", "Free", offer.Shipping)
	}
}

func TestUPCITEMDBResponseUnmarshalNullListPrice(t *testing.T) {
	body := []byte(`{
		"items": [{
			"offers": [{
				"list_price": null,
				"shipping": null
			}]
		}]
	}`)

	var result UPCITEMDBResponse
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("unexpected unmarshal error: %v", err)
	}

	if len(result.Items) == 0 || len(result.Items[0].Offers) == 0 {
		t.Fatalf("expected at least one item with one offer, got items=%d", len(result.Items))
	}

	offer := result.Items[0].Offers[0]
	if offer.ListPrice != "" {
		t.Fatalf("expected empty list_price, got %q", offer.ListPrice)
	}
	if offer.Shipping != "" {
		t.Fatalf("expected empty shipping, got %q", offer.Shipping)
	}
}

func TestFlexibleStringRejectsCompositeTypes(t *testing.T) {
	cases := map[string]string{
		"object": `{"foo":"bar"}`,
		"array":  `[1,2,3]`,
		"bool":   `true`,
	}

	for name, payload := range cases {
		t.Run(name, func(t *testing.T) {
			var f flexibleString
			if err := f.UnmarshalJSON([]byte(payload)); err == nil {
				t.Fatalf("expected error for %s payload, got nil (value=%q)", name, f)
			}
		})
	}
}

func TestFlexibleStringHandlesLeadingWhitespace(t *testing.T) {
	var f flexibleString
	if err := f.UnmarshalJSON([]byte("   12.50")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if f != "12.50" {
		t.Fatalf("expected %q, got %q", "12.50", f)
	}
}

func TestBuildOpenFactsBarcodeProduct(t *testing.T) {
	product, ok := buildOpenFactsBarcodeProduct("openbeautyfacts.org", "3600522058124", openFactsProduct{
		ProductName:   "Shower Gel",
		Brands:        "Example Brand",
		GenericName:   "Body wash",
		Categories:    "Hygiene, Shower",
		Quantity:      "250 ml",
		ImageFrontURL: "http://images.openbeautyfacts.org/images/products/360/052/205/8124/front_en.1.400.jpg",
	})

	if !ok {
		t.Fatal("expected product to be built")
	}
	if product.Barcode != "3600522058124" {
		t.Fatalf("unexpected barcode: %s", product.Barcode)
	}
	if product.SearchEngineName != "openbeautyfacts.org" {
		t.Fatalf("unexpected source name: %s", product.SearchEngineName)
	}
	if product.Item.Name != "Shower Gel" {
		t.Fatalf("unexpected product name: %s", product.Item.Name)
	}
	if product.Manufacturer != "Example Brand" {
		t.Fatalf("unexpected manufacturer: %s", product.Manufacturer)
	}
	if product.Item.Description != "Body wash | Hygiene, Shower | 250 ml" {
		t.Fatalf("unexpected description: %s", product.Item.Description)
	}
	if product.ImageURL != "https://images.openbeautyfacts.org/images/products/360/052/205/8124/front_en.1.400.jpg" {
		t.Fatalf("unexpected image URL: %s", product.ImageURL)
	}
}

func TestBuildOpenFactsBarcodeProductFallsBackToGenericName(t *testing.T) {
	product, ok := buildOpenFactsBarcodeProduct("openproductsfacts.org", "1234567890123", openFactsProduct{
		GenericName: "Replacement filter",
		Categories:  "Appliance parts",
	})

	if !ok {
		t.Fatal("expected product to be built")
	}
	if product.Item.Name != "Replacement filter" {
		t.Fatalf("unexpected product name: %s", product.Item.Name)
	}
	if product.Item.Description != "Appliance parts" {
		t.Fatalf("unexpected description: %s", product.Item.Description)
	}
}

func TestBuildOpenFactsBarcodeProductRequiresName(t *testing.T) {
	_, ok := buildOpenFactsBarcodeProduct("openfoodfacts.org", "1234567890123", openFactsProduct{})
	if ok {
		t.Fatal("expected empty product to be ignored")
	}
}

func TestBuildOpenFactsBarcodeProductRejectsUntrustedImageHost(t *testing.T) {
	product, ok := buildOpenFactsBarcodeProduct("openfoodfacts.org", "1234567890123", openFactsProduct{
		ProductName: "Example Product",
		ImageURL:    "https://example.com/image.jpg",
	})

	if !ok {
		t.Fatal("expected product to be built")
	}
	if product.ImageURL != "" {
		t.Fatalf("expected untrusted image URL to be cleared, got %q", product.ImageURL)
	}
}

func TestBuildOpenFactsBarcodeProductRejectsUnsupportedImageScheme(t *testing.T) {
	product, ok := buildOpenFactsBarcodeProduct("openfoodfacts.org", "1234567890123", openFactsProduct{
		ProductName: "Example Product",
		ImageURL:    "ftp://images.openfoodfacts.org/image.jpg",
	})

	if !ok {
		t.Fatal("expected product to be built")
	}
	if product.ImageURL != "" {
		t.Fatalf("expected unsupported image URL to be cleared, got %q", product.ImageURL)
	}
}

func TestSanitizeHeaderRemovesControlCharacters(t *testing.T) {
	got := sanitizeHeader("owner@example.com\r\nInjected: value\t")
	if got != "owner@example.comInjected: value" {
		t.Fatalf("unexpected sanitized header: %q", got)
	}
}

func TestLookupDiscogsMapsVinylRelease(t *testing.T) {
	originalClient := barcodeHTTPClient
	barcodeHTTPClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.discogs.com" {
			t.Fatalf("unexpected host: %s", r.URL.Host)
		}
		if got := r.Header.Get("Authorization"); got != "Discogs token=test-token" {
			t.Fatalf("unexpected authorization header: %q", got)
		}
		body := ""
		switch r.URL.Path {
		case "/database/search":
			if r.URL.Query().Get("barcode") != "602508888073" {
				t.Fatalf("unexpected barcode query: %s", r.URL.RawQuery)
			}
			if r.URL.Query().Get("format") != "vinyl" || r.URL.Query().Get("type") != "release" || r.URL.Query().Get("per_page") != "10" {
				t.Fatalf("expected vinyl release filters: %s", r.URL.RawQuery)
			}
			body = `{"results":[{"id":15703104,"title":"Agnes Chan - あなたにありがとう","country":"Japan","year":"1977","format":["Vinyl","LP"],"label":["Warner Bros. Records"],"catno":"L-10091W","genre":["Pop"],"style":["Kayōkyoku"],"cover_image":"https://i.discogs.com/example.jpg","uri":"/release/15703104-Agnes-Chan"}]}`
		case "/releases/15703104":
			body = `{"id":15703104,"master_id":12345,"country":"Japan","released":"1977-08-25","genres":["Pop"],"styles":["Kayōkyoku"],"notes":"Gatefold sleeve.","labels":[{"name":"Warner Bros. Records","catno":"L-10091W"}],"formats":[{"name":"Vinyl","qty":"1","descriptions":["LP","Album"]}],"companies":[{"name":"Example Pressing","entity_type_name":"Pressed By"}],"identifiers":[{"type":"Barcode","value":"602508888073"},{"type":" ","value":"Unnamed identifier"},{"type":" Matrix / Runout ","value":"L-10091W-A","description":" Side A "}],"tracklist":[
				{"position":"A1","title":"ありがとう","duration":"3:10","type_":"track"},
				{"title":"Suite","type_":"index","sub_tracks":[
					{"position":"A2.1","title":"Intro","type_":"track"},
					{"title":"Part two","type_":"index","sub_tracks":[
						{"title":"Interlude","duration":"2:00","type_":"track"},
						{"title":"Coda","type_":"track"}
					]}
				]},
				{"title":"Side B","type_":"heading"},
				{"position":"B1","title":"虹","duration":"4:02","type_":"track"},
				{"position":"B2","title":"No duration","duration":" ","type_":"track"}
			]}`
		default:
			t.Fatalf("unexpected Discogs path: %s", r.URL.Path)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(body)),
			Request:    r,
		}, nil
	})}
	t.Cleanup(func() { barcodeHTTPClient = originalClient })

	products, err := lookupDiscogs(context.Background(), "test-token", "602508888073")
	if err != nil {
		t.Fatalf("lookup Discogs: %v", err)
	}
	if len(products) != 1 {
		t.Fatalf("expected one result, got %d", len(products))
	}
	p := products[0]
	if p.SearchEngineName != "discogs.com" || p.Barcode != "602508888073" {
		t.Fatalf("unexpected source metadata: %+v", p)
	}
	if p.Item.Name != "Agnes Chan - あなたにありがとう" {
		t.Fatalf("unexpected name: %s", p.Item.Name)
	}
	if p.Manufacturer != "Warner Bros. Records" || p.ModelNumber != "L-10091W" {
		t.Fatalf("unexpected label/catalogue mapping: %+v", p)
	}
	if p.Item.Description != "[Data provided by Discogs.](https://www.discogs.com/release/15703104)" {
		t.Fatalf("unexpected compact Discogs description: %s", p.Item.Description)
	}
	fieldValues := make(map[string]string, len(p.Fields))
	for _, field := range p.Fields {
		if strings.TrimSpace(field.Name) == "" {
			t.Fatalf("unnamed identifier must not be imported: %+v", field)
		}
		fieldValues[field.Name] = field.TextValue
	}
	for name, expected := range map[string]string{
		"Discogs Release ID":       "15703104",
		"Discogs Master ID":        "12345",
		"Release Date":             "1977-08-25",
		"Format":                   "1 x, Vinyl, LP, Album",
		"Pressed By":               "Example Pressing",
		"Matrix / Runout (Side A)": "L-10091W-A",
		"Tracklist":                "A1 — ありがとう — 3:10; A2.1 — Intro; Interlude — 2:00; Coda; B1 — 虹 — 4:02; B2 — No duration",
		"Edition Notes":            "Gatefold sleeve.",
	} {
		if fieldValues[name] != expected {
			t.Fatalf("unexpected %s field: got %q want %q", name, fieldValues[name], expected)
		}
	}
}

func TestLookupDiscogsHonorsRequestCancellation(t *testing.T) {
	originalClient := barcodeHTTPClient
	barcodeHTTPClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	})}
	t.Cleanup(func() { barcodeHTTPClient = originalClient })

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := lookupDiscogs(ctx, "test-token", "1234567890123")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected request cancellation, got %v", err)
	}
}

func TestLookupDiscogsBoundsDetailEnrichmentTime(t *testing.T) {
	originalClient := barcodeHTTPClient
	originalTimeout := discogsDetailLookupTimeout
	discogsDetailLookupTimeout = 20 * time.Millisecond
	detailCalls := 0
	barcodeHTTPClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/database/search" {
			body := `{"results":[{"id":1,"title":"First","label":["Label 1"]},{"id":2,"title":"Second","label":["Label 2"],"year":1977}]}`
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader(body)),
				Request:    r,
			}, nil
		}

		detailCalls++
		<-r.Context().Done()
		return nil, r.Context().Err()
	})}
	t.Cleanup(func() {
		barcodeHTTPClient = originalClient
		discogsDetailLookupTimeout = originalTimeout
	})

	started := time.Now()
	products, err := lookupDiscogs(context.Background(), "test-token", "1234567890123")
	if err != nil {
		t.Fatalf("lookup Discogs: %v", err)
	}
	if elapsed := time.Since(started); elapsed > 200*time.Millisecond {
		t.Fatalf("detail enrichment exceeded its overall budget: %s", elapsed)
	}
	if detailCalls != 1 {
		t.Fatalf("expected no new detail requests after deadline, got %d", detailCalls)
	}
	if len(products) != 2 {
		t.Fatalf("expected both fallback products, got %d", len(products))
	}
	if products[0].Manufacturer != "Label 1" || products[1].Manufacturer != "Label 2" {
		t.Fatalf("expected search-result fallbacks, got %+v", products)
	}
	for _, field := range products[1].Fields {
		if field.Name == "Release Year" && field.TextValue == "1977" {
			return
		}
	}
	t.Fatal("expected the fallback to keep a numeric year")
}

func TestLookupDiscogsFallsBackWhenDetailsReferToAnotherRelease(t *testing.T) {
	originalClient := barcodeHTTPClient
	barcodeHTTPClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		body := `{"results":[{"id":42,"title":"Selected pressing","label":["Correct Label"]}]}`
		if r.URL.Path == "/releases/42" {
			body = `{"id":43,"labels":[{"name":"Other Label"}]}`
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})}
	t.Cleanup(func() { barcodeHTTPClient = originalClient })
	products, err := lookupDiscogs(context.Background(), "test-token", "1234567890123")
	if err != nil || len(products) != 1 {
		t.Fatalf("expected one search result, got %v, %v", products, err)
	}
	if products[0].Manufacturer != "Correct Label" || !strings.Contains(products[0].Item.Description, "/release/42)") {
		t.Fatalf("expected metadata from the selected release: %+v", products[0])
	}
}

func TestLookupDiscogsBoundsImportedStrings(t *testing.T) {
	firstLabel := strings.Repeat("Ж", 70)
	secondLabel := strings.Repeat("é", 70)
	catalog := strings.Repeat("盤", 86)
	longDescription := strings.Repeat("Я", 140)
	detailedTitle := strings.Repeat("Я", 140)
	fallbackTitle := "A" + strings.Repeat("盤", 87)

	originalClient := barcodeHTTPClient
	barcodeHTTPClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		status := http.StatusOK
		var body any
		switch r.URL.Path {
		case "/database/search":
			body = map[string]any{"results": []map[string]any{
				{"id": 1, "title": detailedTitle},
				{"id": 2, "title": fallbackTitle, "label": []string{firstLabel, secondLabel}, "catno": catalog},
			}}
		case "/releases/1":
			body = map[string]any{
				"id": 1,
				"labels": []map[string]string{
					{"name": firstLabel, "catno": catalog},
					{"name": secondLabel},
				},
				"identifiers": []map[string]string{
					{"type": fixtureMatrixRunout, "description": longDescription, "value": "RUNOUT-42"},
				},
			}
		case "/releases/2":
			status = http.StatusServiceUnavailable
			body = map[string]string{"message": "Release details unavailable"}
		default:
			t.Fatalf("unexpected Discogs path: %s", r.URL.Path)
		}
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		return &http.Response{
			StatusCode: status,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(string(encoded))),
			Request:    r,
		}, nil
	})}
	t.Cleanup(func() { barcodeHTTPClient = originalClient })

	products, err := lookupDiscogs(context.Background(), "test-token", "1234567890123")
	if err != nil {
		t.Fatalf("lookup Discogs: %v", err)
	}
	if len(products) != 2 {
		t.Fatalf("expected detail and fallback results, got %d", len(products))
	}
	wantLabel := firstLabel + ", " + strings.Repeat("é", 55) + "..."
	wantCatalog := strings.Repeat("盤", 84) + "..."
	wantTitles := []string{strings.Repeat("Я", 126) + "...", "A" + strings.Repeat("盤", 83) + "..."}
	for i, p := range products {
		if p.Item.Name != wantTitles[i] {
			t.Errorf("result %d: want title %q, got %q", i, wantTitles[i], p.Item.Name)
		}
		if p.Manufacturer != wantLabel || p.ModelNumber != wantCatalog {
			t.Errorf("%s: expected valid 255-byte identifications, got manufacturer %d bytes and model %d bytes",
				p.Item.Name, len(p.Manufacturer), len(p.ModelNumber))
		}
	}

	wantName := fixtureMatrixRunout + " (" + strings.Repeat("Я", 117) + "..."
	for _, field := range products[0].Fields {
		if field.TextValue == "RUNOUT-42" {
			if field.Name != wantName {
				t.Errorf("expected a UTF-8-safe identifier name within 255 bytes, got %q", field.Name)
			}
			return
		}
	}
	t.Fatal("expected the identifier value to be preserved")
}

func TestDiscogsTextFieldTruncatesToSchemaByteLimit(t *testing.T) {
	field := discogsTextField("Tracklist", strings.Repeat("A1 — Длинное название; ", 40))
	if len(field.TextValue) > 500 {
		t.Fatalf("field exceeds schema limit: %d bytes", len(field.TextValue))
	}
	if !utf8.ValidString(field.TextValue) {
		t.Fatal("truncated field is not valid UTF-8")
	}
	if !strings.HasSuffix(field.TextValue, "...") {
		t.Fatalf("expected truncation suffix, got %q", field.TextValue)
	}
}

func TestLookupDiscogsRequiresToken(t *testing.T) {
	if _, err := lookupDiscogs(context.Background(), "", "1234567890123"); err == nil {
		t.Fatal("expected missing token error")
	}
}

// TestFetchImageBase64_BlocksInternalDestinations guards against SSRF through the
// barcode image fetch: image URLs come from third-party product data, and a
// redirect or a rebinding hostname must not let the server reach loopback.
func TestFetchImageBase64_BlocksInternalDestinations(t *testing.T) {
	var hits atomic.Int32
	internal := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("\x89PNG\r\n\x1a\n"))
	}))
	defer internal.Close()

	_, err := fetchImageBase64(context.Background(), internal.URL+"/internal.png")
	if err == nil || !strings.Contains(err.Error(), "blocked by SSRF policy") {
		t.Fatalf("expected SSRF policy error, got %v", err)
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("loopback server was contacted %d times", n)
	}
}

func TestEnrichBarcodeImagesSharesDeadlineAndKeepsProductMetadata(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	originalClient := barcodeImageHTTPClient
	t.Cleanup(func() { barcodeImageHTTPClient = originalClient })
	var firstDeadline time.Time
	var calls []string
	barcodeImageHTTPClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		deadline, ok := r.Context().Deadline()
		if !ok {
			t.Fatal("expected a deadline for cover requests")
		}
		calls = append(calls, r.URL.Path)
		if r.URL.Path == "/first.png" {
			firstDeadline = deadline
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": {"image/png"}},
				Body:       io.NopCloser(strings.NewReader("\x89PNG\r\n\x1a\n")),
			}, nil
		}
		if !deadline.Equal(firstDeadline) {
			t.Fatal("cover requests must share one deadline")
		}
		cancel()
		return nil, r.Context().Err()
	})}

	products := []repo.BarcodeProduct{
		{Barcode: "first", ImageURL: "https://example.com/first.png"},
		{Barcode: "slow", ImageURL: "https://example.com/slow.png"},
		{Barcode: "remaining", ImageURL: "https://example.com/remaining.png"},
	}
	enrichBarcodeImages(ctx, products)

	if len(calls) != 2 || calls[1] != "/slow.png" {
		t.Fatalf("expected to stop fetching after cancellation, got %v", calls)
	}
	if products[0].ImageBase64 == "" || products[1].ImageBase64 != "" || products[2].ImageBase64 != "" {
		t.Fatal("expected only the cover fetched before cancellation")
	}
	if products[2].Barcode != "remaining" || products[2].ImageURL == "" {
		t.Fatal("expected product metadata to survive cancellation")
	}
}

// runProductSearch drives the handler against stubbed providers and returns the
// response plus the hosts that were contacted.
func runProductSearch(
	t *testing.T,
	conf config.BarcodeAPIConf,
	target string,
	respond func(host string) (int, string),
) (*httptest.ResponseRecorder, []string) {
	t.Helper()

	var mu sync.Mutex
	hosts := []string{}
	originalClient, originalImageClient := barcodeHTTPClient, barcodeImageHTTPClient
	barcodeHTTPClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		hosts = append(hosts, r.URL.Host)
		mu.Unlock()
		status, body := respond(r.URL.Host)
		return &http.Response{
			StatusCode: status,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(body)),
			Request:    r,
		}, nil
	})}
	barcodeImageHTTPClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		hosts = append(hosts, r.URL.Host)
		mu.Unlock()
		return nil, errors.New("image host unreachable")
	})}
	t.Cleanup(func() { barcodeHTTPClient, barcodeImageHTTPClient = originalClient, originalImageClient })

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, target, nil)
	if err := (&V1Controller{}).HandleProductSearchFromBarcode(conf)(recorder, request); err != nil {
		t.Fatalf("handler: %v", err)
	}
	slices.Sort(hosts)
	return recorder, hosts
}

func stubProductResponses(host string) (int, string) {
	switch host {
	case upcHost:
		return http.StatusOK, `{"items":[{"title":"UPC product","images":["https://images.example.com/a.jpg"]}]}`
	case "world.openfoodfacts.org":
		return http.StatusOK, `{"status":1,"product":{"product_name":"Food product"}}`
	}
	return http.StatusNotFound, ""
}

func TestBarcodeSearchProviderSelection(t *testing.T) {
	const base = "/?productEAN=036000291452"
	allHosts := []string{
		upcHost, "images.example.com", "world.openbeautyfacts.org",
		"world.openfoodfacts.org", "world.openproductsfacts.org",
	}

	cases := []struct {
		name   string
		query  string
		hosts  []string
		names  []string
		status string
	}{
		{name: "absent parameters keep every provider", hosts: allHosts, names: []string{"UPC product", "Food product"}},
		{
			name:  "selection and order",
			query: "&providers=openfoodfacts.org,upcitemdb.com,openfoodfacts.org&includeImages=false",
			hosts: []string{upcHost, "world.openfoodfacts.org"},
			names: []string{"Food product", "UPC product"},
		},
		{name: "empty list contacts nobody", query: "&providers=", hosts: []string{}},
		{name: "unknown names contact nobody", query: "&providers=example.com", hosts: []string{}},
		{
			name:   "a token provider without a token is reported",
			query:  "&providers=discogs.com",
			hosts:  []string{},
			status: "not-configured",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			recorder, hosts := runProductSearch(t, config.BarcodeAPIConf{}, base+tc.query, stubProductResponses)
			if !slices.Equal(hosts, tc.hosts) {
				t.Fatalf("hosts = %v, want %v", hosts, tc.hosts)
			}
			if got := recorder.Header().Get(productLookupStatusHeader); got != tc.status {
				t.Fatalf("status header = %q, want %q", got, tc.status)
			}
			if len(tc.names) == 0 {
				if recorder.Code != http.StatusNoContent {
					t.Fatalf("status = %d, want 204", recorder.Code)
				}
				return
			}
			var products []repo.BarcodeProduct
			if err := json.Unmarshal(recorder.Body.Bytes(), &products); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			names := make([]string, len(products))
			for i, p := range products {
				names[i] = p.Item.Name
			}
			if !slices.Equal(names, tc.names) {
				t.Fatalf("names = %v, want %v", names, tc.names)
			}
		})
	}
}

func TestBarcodeSearchReportsProviderFailures(t *testing.T) {
	recorder, _ := runProductSearch(t, config.BarcodeAPIConf{}, "/?productEAN=036000291452",
		func(host string) (int, string) {
			switch host {
			case upcHost:
				return http.StatusTooManyRequests, ""
			case "world.openfoodfacts.org":
				return http.StatusInternalServerError, "secret upstream detail"
			case "world.openbeautyfacts.org":
				return http.StatusGatewayTimeout, ""
			}
			return http.StatusNotFound, ""
		})
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", recorder.Code)
	}
	want := "rate-limited,timeout,unavailable"
	if got := recorder.Header().Get(productLookupStatusHeader); got != want {
		t.Fatalf("status header = %q, want %q", got, want)
	}
}

func TestClassifyLookupError(t *testing.T) {
	if got := classifyLookupError(&providerStatusError{provider: "x", status: http.StatusNotFound}); got != "" {
		t.Fatalf("404 = %q, want no failure", got)
	}
	if got := classifyLookupError(fmt.Errorf("get: %w", context.DeadlineExceeded)); got != lookupTimeout {
		t.Fatalf("deadline = %q, want timeout", got)
	}
}
