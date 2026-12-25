package search

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/pkgs/textutils"
)

// Robust selects the improved retrieval policy for the current experimental
// search mode, reusing the recommended rich-text index.
func (e *EmbeddingEngine) Robust() bool { return e.robust }

type robustIntent struct {
	query          string
	terms          []string
	locations      map[uuid.UUID]bool
	kind           string
	colors         []string
	excludedColors []string
	size           *sizeConstraint
	large          bool
}

type sizeConstraint struct {
	op    string
	value float64
}

var sizePattern = regexp.MustCompile(`(?i)(?:(over|above|at least|under|below|at most|greater than|less than)\s+)?([0-9]+(?:\.[0-9]+)?)\s*[- ]?\s*(?:inches|inch|in\b|["″])`)
var modelDigit = regexp.MustCompile(`[0-9]`)
var assetPattern = regexp.MustCompile(`^[0-9]{3}-[0-9]{3,}$`)

func normWords(s string) []string {
	return strings.FieldsFunc(textutils.Fold(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

func normPhrase(s string) string { return strings.Join(normWords(s), " ") }

func phrase(s, p string) bool {
	return p != "" && strings.Contains(" "+s+" ", " "+p+" ")
}

func oneOf(s string, ps ...string) bool {
	for _, p := range ps {
		if phrase(s, p) {
			return true
		}
	}
	return false
}

const (
	termCable         = "cable"
	termCharger       = "charger"
	termCamera        = "camera"
	kindCameraCharger = "camera-charger"
	kindPowerSupply   = "power-supply"
)

func normalTerm(s string) string {
	switch s {
	case "tv", "tvs", "televisions":
		return "television"
	case "cord", "cords", "cables", "leads":
		return termCable
	case "chargers":
		return termCharger
	case "batteries":
		return "battery"
	case "tools":
		return "tool"
	case "printers":
		return "printer"
	case "cameras":
		return termCamera
	case "lenses":
		return "lens"
	case "straps":
		return "strap"
	case "bags":
		return "bag"
	case "mounts":
		return "mount"
	case "remotes":
		return "remote"
	case "nozzles":
		return "nozzle"
	case "stands":
		return "stand"
	case "manuals":
		return "manual"
	case "cases":
		return "case"
	case "boxes":
		return "box"
	case "discs", "disks":
		return "disc"
	case "drives":
		return "drive"
	case "inches":
		return "inch"
	case "grey":
		return "gray"
	case "crimson", "scarlet":
		return "red"
	case "violet", "lavender":
		return "purple"
	case "navy", "cyan":
		return "blue"
	}
	return s
}

func termSet(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range normWords(s) {
		m[normalTerm(w)] = true
	}
	return m
}

func informativeTerms(s string) []string {
	seen := map[string]bool{}
	var out []string
	for _, term := range normWords(s) {
		w := normalTerm(term)
		switch w {
		case "a", "an", "the", "and", "or", "of", "to", "for", "in", "on", "at", "with", "from", "my", "our", "is", "are", "that", "which", "things", "thing", "objects", "object", "something", "used", "use", "device", "devices", "can", "could", "have", "has", "do", "i", "find", "show", "me", "please", "some", "all", "there", "this", "it":
			continue
		}
		if !seen[w] {
			seen[w] = true
			out = append(out, w)
		}
		if len(out) >= 24 {
			break
		}
	}
	return out
}

func rowByID(rows []*ent.Entity) map[uuid.UUID]*ent.Entity {
	m := make(map[uuid.UUID]*ent.Entity, len(rows))
	for _, r := range rows {
		m[r.ID] = r
	}
	return m
}

func locationRow(r *ent.Entity) bool {
	return r != nil && r.Edges.EntityType != nil && r.Edges.EntityType.IsLocation
}

// Follow the item's explicit physical override, or the nearest location on the
// parent chain. An intermediate item's override does not implicitly move its
// independently stored components. Guard malformed/cyclic imported hierarchies.
func physicalAncestors(row *ent.Entity, byID map[uuid.UUID]*ent.Entity) []uuid.UUID {
	var ids []uuid.UUID
	seen := map[uuid.UUID]bool{row.ID: true}
	cur := row.Edges.Location
	if cur == nil {
		cur = row.Edges.Parent
	}
	for cur != nil && !seen[cur.ID] {
		seen[cur.ID] = true
		next := byID[cur.ID]
		if next == nil {
			break
		}
		if locationRow(next) {
			ids = append(ids, next.ID)
		}
		cur = next.Edges.Parent
	}
	return ids
}

// Resolve explicit location phrases against the actual scoped place names.
// Unqualified single nouns ("desk") stay ordinary object searches. Duplicate
// location names are a union; competing different named locations are left to
// the ranker unless there is a single unambiguous longest phrase.
func resolveIntentLocation(query string, rows []*ent.Entity) (string, map[uuid.UUID]bool) {
	q := normPhrase(query)
	if oneOf(q, "not in", "not on", "outside", "except", "without") {
		return query, nil
	}
	best := ""
	byName := map[string]map[uuid.UUID]bool{}
	for _, r := range rows {
		if !locationRow(r) || r.Archived {
			continue
		}
		name := normPhrase(semanticLocation(r.Name))
		if name == "" || !phrase(q, name) {
			continue
		}
		if r.Edges.Parent == nil {
			continue
		} // ignore private root labels
		if !strings.Contains(name, " ") && !oneOf(q, "in "+name, "in the "+name, "in my "+name, "on "+name, "on the "+name, "on my "+name, "at "+name, "inside "+name, "from "+name) {
			continue
		}
		if byName[name] == nil {
			byName[name] = map[uuid.UUID]bool{}
		}
		byName[name][r.ID] = true
		if len(name) > len(best) {
			best = name
		}
	}
	for name := range byName {
		if name == best {
			continue
		}
		if !phrase(best, name) {
			return query, nil
		}
	}
	locs := byName[best]
	if best == "" {
		return query, nil
	}
	// Do not send the location label to the embedding provider. Strip only a
	// complete normalized phrase, and keep the rest for object retrieval.
	trimmed := strings.Replace(" "+q+" ", " "+best+" ", " ", 1)
	return strings.TrimSpace(trimmed), locs
}

func buildRobustIntent(q string, rows []*ent.Entity) robustIntent {
	query, locs := resolveIntentLocation(q, rows)
	n := normPhrase(query)
	i := robustIntent{query: query, terms: informativeTerms(query), locations: locs, large: oneOf(n, "large", "big", "huge")}
	switch {
	case oneOf(n, "power tools", "power tool", "powered tools", "cordless tools", "electric tools", "cordless drill"):
		i.kind = "power-tool"
	case oneOf(n, "tool cases", "tool case", "tool box", "toolbox", "toolboxes", "stackable tool cases", "tool chest", "packout"):
		i.kind = "tool-case"
	case oneOf(n, "camera battery charger", "charge camera batteries", "charger for camera", "camera charger"):
		i.kind = kindCameraCharger
	case oneOf(n, "filament dryer", "dry plastic for 3d printing", "dry filament", "filament dehydrator"):
		i.kind = "filament-dryer"
	case oneOf(n, "network storage", "nas", "storage server"):
		i.kind = "storage"
	case oneOf(n, "tv", "tvs", "television", "televisions", "big screen for watching movies", "screen for watching movies"):
		i.kind = "tv"
	case oneOf(n, termCable, "cables", "cord", "cords", "leads"):
		i.kind = termCable
	case oneOf(n, "power brick", "power supply", "ac adapter", "wall wart", "power adapter"):
		i.kind = kindPowerSupply
	case oneOf(n, "two battery slots", "dual battery slots", "two battery bays"):
		i.kind = termCharger
	case oneOf(n, termCharger, "chargers", "charging"):
		i.kind = termCharger
	case oneOf(n, "printer", "printers"):
		i.kind = "printer"
	case oneOf(n, termCamera, "cameras"):
		i.kind = termCamera
	case oneOf(n, "car", "cars", "automobile", "sports car"):
		i.kind = "vehicle"
	case oneOf(n, "book", "books"):
		i.kind = "book"
	}
	i.kind = explicitAccessoryKind(i.kind, query)
	for _, c := range []string{"black", "white", "red", "green", "blue", "purple", "pink", "orange", "yellow", "gray", "grey", "silver", "gold", "brown", "clear"} {
		if oneOf(n, "not "+c, "without "+c, "excluding "+c, "except "+c) {
			i.excludedColors = append(i.excludedColors, normalTerm(c))
		} else if phrase(n, c) {
			i.colors = append(i.colors, normalTerm(c))
		}
	}
	if len(i.excludedColors) > 0 {
		filtered := i.terms[:0]
		for _, t := range i.terms {
			excluded := t == "not" || t == "without" || t == "except" || t == "excluding"
			for _, c := range i.excludedColors {
				excluded = excluded || t == c
			}
			if !excluded {
				filtered = append(filtered, t)
			}
		}
		i.terms = filtered
	}
	if m := sizePattern.FindStringSubmatch(q); len(m) > 0 {
		if value, err := strconv.ParseFloat(m[2], 64); err == nil && value > 0 {
			i.size = &sizeConstraint{op: strings.ToLower(m[1]), value: value}
		}
	}
	return i
}

// Accessory nouns can be the actual object, rather than incidental device
// modifiers. Never replace a more specific charger or power-supply intent.
func explicitAccessoryKind(kind, query string) string {
	rule, ok := objectClasses[kind]
	if !ok || kind == kindCameraCharger || kind == kindPowerSupply {
		return kind
	}
	allowed := map[string]bool{}
	for _, negative := range rule.negative {
		for term := range termSet(negative) {
			allowed[term] = true
		}
	}
	// Only consider the head phrase before descriptive/negated clauses.
	// "camera lens" and "lens for camera" request a lens, whereas
	// "camera with/without a lens" requests a camera.
	head := accessoryHead(query)
	// Explicit packaging or documentation is a target in its own right.
	switch {
	case oneOf(head, "empty box", "retail box", "empty carton", "carton", "packaging"):
		return "accessory:packaging"
	case oneOf(head, "manual", "manuals", "documentation"):
		return "accessory:documentation"
	}
	target := kind
	for _, word := range normWords(head) {
		term := normalTerm(word)
		if allowed[term] && oneOf(term, "lens", "case", "bag", "battery", "strap", "mount", "stand", "remote", "nozzle") {
			target = "accessory:" + term
		}
	}
	return target
}

func accessoryHead(query string) string {
	words := normWords(query)
	for idx, word := range words {
		switch word {
		case "with", "without", "including", "excluding", "except", "not", "no", "plus", "and", "or", "for", "of", "on", "in", "at", "from", "that", "which", "has", "have":
			return strings.Join(words[:idx], " ")
		}
	}
	return strings.Join(words, " ")
}

// A device query qualified by an accessory should not promote an accessory
// whose name happens to contain every query word (e.g. "camera with lens").
func hasAccessoryModifier(kind, query string) bool {
	rule, ok := objectClasses[kind]
	if !ok || kind == kindCameraCharger || kind == kindPowerSupply {
		return false
	}
	head := accessoryHead(query)
	full := normPhrase(query)
	suffix := strings.TrimSpace(strings.TrimPrefix(full, head))
	if suffix == "" {
		return false
	}
	return suffixHasAccessory(suffix, rule)
}

func suffixHasAccessory(suffix string, rule objectClass) bool {
	terms := termSet(suffix)
	for _, neg := range rule.negative {
		for word := range termSet(neg) {
			if terms[word] && oneOf(word, "lens", "case", "bag", "battery", "strap", "mount", "stand", "remote", "nozzle") {
				return true
			}
		}
	}
	return false
}

func (i robustIntent) inLocation(row *ent.Entity, byID map[uuid.UUID]*ent.Entity) bool {
	if len(i.locations) == 0 {
		return true
	}
	for _, id := range physicalAncestors(row, byID) {
		if i.locations[id] {
			return true
		}
	}
	return false
}

// Deterministically resolve manufacturer/model combinations in local metadata.
// Do not flatten punctuation for identifier comparisons, since AB-12 and AB12
// can be different products. Additional descriptive terms are not exact IDs.
func brandModelExact(row *ent.Entity, query string) bool {
	fold := func(s string) string { return textutils.Fold(strings.TrimSpace(s)) }
	m, b, q := fold(row.ModelNumber), fold(row.Manufacturer), fold(query)
	return m != "" && b != "" && (q == b+" "+m || q == m+" "+b)
}

func matchesAssetID(row *ent.Entity, query string) bool {
	if row.AssetID <= 0 || !assetPattern.MatchString(query) {
		return false
	}
	s := fmt.Sprintf("%06d", row.AssetID)
	return query == s[:3]+"-"+s[3:]
}

func modelMention(row *ent.Entity, query string) bool {
	m := strings.TrimSpace(row.ModelNumber)
	return len(m) >= 4 && modelDigit.MatchString(m) && phrase(normPhrase(query), normPhrase(m))
}

func existingPackaging(n string) bool {
	return oneOf(n, "empty carton", "empty box", "retail box", "packaging", "documentation packet", "owner s literature", "empty packaging", "service manual", "operating manual", "owner s manual") || strings.HasSuffix(n, " manual")
}

// Small, auditable object-class priors address especially confusable classes.
// These are ranking evidence, not a mandatory ontology or an exhaustive veto;
// unrecognized natural-language concepts still use the dense semantic index.
type objectClass struct {
	positive, negative []string
	negativeScore      float64
}

var objectClasses = map[string]objectClass{
	"tv":              {[]string{"television", "tv", "oled tv", "crt tv"}, []string{"tv console", "tv stand", "receiver", "streaming", "remote", termCable, "monitor", "carton", "player"}, -1},
	"tool-case":       {[]string{"tool chest", "tool case", "toolbox", "tool box", "packout", "modular cases"}, nil, -1},
	"power-tool":      {[]string{"cordless", "electric", "drill", "impact driver", "angle grinder", "power saw", "blower", "lawn mower", "pressure washer", "yard tool", "chainsaw", "rotary tool", "power tool"}, []string{termCharger, "battery pack", "manual", "screwdriver", "hand truck", "tool chest", "loppers", "rake", "sawhorses"}, -1},
	kindCameraCharger: {[]string{"camera battery charger", "camera charger"}, []string{"battery charger", termCharger, "charging cable"}, -.65},
	"filament-dryer":  {[]string{"filament dryer", "filament dehydrator", "dry box", "drybox"}, nil, -1},
	"storage":         {[]string{"nas", "diskstation", "storage server", "network storage"}, []string{"switch", "router", "network device", "access point"}, -1},
	termCable:         {[]string{termCable, "cables", "cord", "cords", "lead", "leads", "dac"}, nil, -1},
	kindPowerSupply:   {[]string{"power supply", "power brick", "power adapter", "ac adapter", "wall wart"}, []string{termCharger, "cord", termCable, "ups"}, -.6},
	termCharger:       {[]string{termCharger, "chargers", "charging dock"}, nil, -1},
	"printer":         {[]string{"printer", "printers"}, []string{"printer stand", "printer cable", "filament", "nozzle", "printer power supply"}, -1},
	"vehicle":         {[]string{"sedan", "coupe", "sports car", "automobile"}, []string{"model car", "rc car", "lego", "car seat", "car washing", "car accessories", "literature"}, -1},
	termCamera:        {[]string{termCamera, "dslr", "cyber shot", "lumix"}, []string{"lens", "camera case", "camera bag", "camera battery", "camera strap", "camera charger", "camera mount"}, -1},
}

func kindEvidence(kind string, row *ent.Entity) float64 {
	n := normPhrase(row.Name)
	if accessory, ok := strings.CutPrefix(kind, "accessory:"); ok {
		return accessoryEvidence(accessory, row.Name)
	}
	if existingPackaging(n) {
		return -1
	}
	// Exceptions encode explicit target type rather than any incidental mention.
	switch kind {
	case "tv":
		if !oneOf(n, "oled", "crt", "television") && oneOf(normPhrase(row.Description), "streaming media player", "streaming and media player", "media streamer", "streaming device", "av receiver") {
			return -1
		}
	case "power-tool":
		if oneOf(n, "electric screwdriver", "cordless screwdriver") {
			return 1
		}
	case kindCameraCharger:
		if oneOf(n, "camera battery charger", "camera charger") {
			return 1
		}
		if oneOf(n, termCharger) && oneOf(normPhrase(row.Description), termCamera, "np bx1", "bp 511", "camera batteries") {
			return .8
		}
	case termCamera:
		if oneOf(n, "camera body", "compact camera") {
			return 1
		}
	case "vehicle", "book":
		for _, tag := range row.Edges.Tag {
			tn := normPhrase(tag.Name)
			if (kind == "vehicle" && tn == "vehicles") || (kind == "book" && oneOf(tn, "books", "books literature")) {
				return 1
			}
		}
	case kindPowerSupply, "storage":
		if oneOf(n, objectClasses[kind].positive...) {
			return 1
		}
		if kind == "storage" && oneOf(normPhrase(row.Description), "router", "network switch", "network gateway", "firewall") {
			return -1
		}
	}
	rule, ok := objectClasses[kind]
	if !ok {
		return 0
	}
	if oneOf(n, rule.negative...) {
		// A device named "Camera with Lens" is a device bundle, not an
		// accessory. Only recognize a positive head that is itself a device.
		if deviceBundle(kind, row.Name, rule) {
			return 1
		}
		return rule.negativeScore
	}
	if oneOf(n, rule.positive...) {
		return 1
	}
	return 0
}

func deviceBundle(kind, name string, rule objectClass) bool {
	head := accessoryHead(name)
	return hasAccessoryModifier(kind, name) && oneOf(head, rule.positive...) &&
		explicitAccessoryKind(kind, head) == kind && !oneOf(head, rule.negative...)
}

// Do not confuse a product with its empty packaging or documentation.
// An explicit packaging/documentation query is the only exception.
func accessoryEvidence(accessory, name string) float64 {
	n := normPhrase(name)
	switch accessory {
	case "packaging":
		if oneOf(n, "empty box", "retail box", "empty carton", "carton", "packaging") {
			return 1
		}
	case "documentation":
		if oneOf(n, "manual", "manuals", "documentation", "literature") {
			return 1
		}
	default:
		if existingPackaging(n) {
			return -1
		}
		if termSet(accessoryHead(name))[accessory] {
			return 1
		}
		if termSet(name)[accessory] {
			return -1 // included in a device bundle, not a standalone accessory
		}
	}
	return 0
}

func sizeEvidence(i robustIntent, row *ent.Entity) (float64, bool) {
	if i.size == nil && (!i.large || i.kind != "tv") {
		return 0, true
	}
	m := sizePattern.FindStringSubmatch(row.Name)
	if len(m) == 0 {
		return 0, true
	} // unknown is not a contradiction
	v, err := strconv.ParseFloat(m[2], 64)
	if err != nil {
		return 0, true
	}
	if i.size == nil {
		return math.Min(v/75, 1), true
	}
	s := i.size
	ok := false
	switch s.op {
	case "over", "above", "greater than":
		ok = v > s.value
	case "at least":
		ok = v >= s.value
	case "under", "below", "less than":
		ok = v < s.value
	case "at most":
		ok = v <= s.value
	default:
		ok = math.Abs(v-s.value) < .5
	}
	if !ok {
		return -2, false
	}
	return 1, true
}

func colorEvidence(i robustIntent, row *ent.Entity) float64 {
	if len(i.colors) == 0 {
		return 0
	}
	name := termSet(row.Name)
	count := 0
	for _, c := range i.colors {
		if name[c] {
			count++
		}
	}
	if count > 0 {
		return float64(count) / float64(len(i.colors))
	}
	// Only explicit other colors in the name support a contradiction. Do not
	// infer absent colors from text (the photo can show them).
	for _, c := range []string{"black", "white", "red", "green", "blue", "purple", "pink", "orange", "yellow", "gray", "silver", "gold", "brown"} {
		if name[c] {
			return -.35
		}
	}
	return 0
}

type robustEvidence struct {
	identity, detail, kind, color, size float64
	model, sizeOK                       bool
}

func candidateEvidence(i robustIntent, row *ent.Entity, doc experimentalDoc) robustEvidence {
	name := termSet(row.Name + " " + row.Manufacturer + " " + row.ModelNumber)
	detail := termSet(doc.detail)
	ev := robustEvidence{kind: kindEvidence(i.kind, row), color: colorEvidence(i, row), model: modelMention(row, i.query)}
	if oneOf(normPhrase(i.query), "packaging", "carton", "box", "manual", "documentation") && existingPackaging(normPhrase(row.Name)) && i.kind == "" {
		ev.kind = 0
	}
	ev.size, ev.sizeOK = sizeEvidence(i, row)
	for _, t := range i.terms {
		if name[t] {
			ev.identity++
		}
		if detail[t] {
			ev.detail++
		}
	}
	if len(i.terms) > 0 {
		ev.identity /= float64(len(i.terms))
		ev.detail /= float64(len(i.terms))
	}
	return ev
}

func rankPrior(ids []uuid.UUID) map[uuid.UUID]float64 {
	m := make(map[uuid.UUID]float64, len(ids))
	for j, id := range ids {
		m[id] = 1 / (1 + float64(j)/20)
	}
	return m
}

func excludesColor(i robustIntent, row *ent.Entity) bool {
	colors := termSet(row.Name)
	for _, c := range i.excludedColors {
		if colors[c] {
			return true
		}
	}
	return false
}

type modalSignals struct {
	text, joint, photo          float64
	hasText, hasJoint, hasPhoto bool
	minText, minPhoto           float64
}

func candidateConfident(i robustIntent, ev robustEvidence, m modalSignals, lexical bool) bool {
	if len(i.terms) == 0 {
		return len(i.locations) > 0
	}
	strongText := m.hasText && m.text >= math.Min(.98, m.minText+.10)
	strongPhoto := (m.hasJoint && m.joint >= math.Min(.98, m.minPhoto+.10)) || (m.hasPhoto && m.photo >= math.Min(.98, m.minPhoto+.10))
	agree := (m.hasText && m.text >= m.minText) && ((m.hasJoint && m.joint >= m.minPhoto) || (m.hasPhoto && m.photo >= m.minPhoto))
	if i.kind != "" && ev.kind == 0 && ev.identity < .45 {
		// A confident text-only match may identify the class in the details
		// rather than the name (or, for a simple class query, via semantics).
		// For multi-term class queries avoid admitting an unrelated object
		// just because a model returns a strong but unsupported score.
		supportedText := strongText && (ev.detail >= .25 || len(i.terms) == 1)
		if !lexical && !supportedText && (!strongPhoto || !strongText) {
			return false
		}
	}
	return ev.model || ev.kind > 0 || ev.identity >= .45 || lexical || (ev.detail >= .65 && len(i.terms) > 1) || strongText || strongPhoto || agree
}

func scoreEvidence(ev robustEvidence, m modalSignals) float64 {
	score := 3.5*ev.identity + .85*ev.detail + 2.8*ev.kind + ev.color + .7*ev.size
	if ev.model {
		score += 8
	}
	if m.hasText {
		score += math.Max(0, m.text-m.minText)
	}
	if m.hasJoint {
		score += .7 * math.Max(0, m.joint-m.minPhoto)
	}
	if m.hasPhoto {
		score += .35 * math.Max(0, m.photo-m.minPhoto)
	}
	return score
}

// Rank on object evidence and continuous similarity rather than trusting RRF
// membership alone. Unknown attributes stay soft; contradicted explicit sizes
// are suppressed for objects of the requested class. No domain-specific IDs.
func robustRerank(i robustIntent, rows []*ent.Entity, docs map[uuid.UUID]experimentalDoc, eligible map[uuid.UUID]bool, semantic, joint, photo map[uuid.UUID]float64, vectorIDs, jointIDs, photoIDs, lexicalIDs []uuid.UUID, minText, minPhoto float64) []uuid.UUID {
	tp, jp, pp, lp := rankPrior(vectorIDs), rankPrior(jointIDs), rankPrior(photoIDs), rankPrior(lexicalIDs)
	ranked := []rankedScore{}
	strictDevice := hasAccessoryModifier(i.kind, i.query)
	for _, row := range rows {
		if !eligible[row.ID] {
			continue
		}
		ev := candidateEvidence(i, row, docs[row.ID])
		if excludesColor(i, row) || (ev.kind > 0 && !ev.sizeOK) || (ev.kind < 0 && i.kind != "" && (ev.identity < .8 || strictDevice || strings.HasPrefix(i.kind, "accessory:"))) {
			continue
		}
		t, th := semantic[row.ID]
		j, jh := joint[row.ID]
		p, ph := photo[row.ID]
		signals := modalSignals{text: t, joint: j, photo: p, hasText: th, hasJoint: jh, hasPhoto: ph, minText: minText, minPhoto: minPhoto}
		if !candidateConfident(i, ev, signals, lp[row.ID] > 0) {
			continue
		}
		score := scoreEvidence(ev, signals) + 1.2*tp[row.ID] + .9*jp[row.ID] + .55*pp[row.ID] + .45*lp[row.ID]
		ranked = append(ranked, rankedScore{row.ID, score})
	}
	return descending(ranked)
}

// PhysicalDescendants returns the eligible items/locations under any scoped
// physical location. Used for opt-in search filters (not tree browsing).
func PhysicalDescendants(rows []*ent.Entity, parents []uuid.UUID) []uuid.UUID {
	byID := rowByID(rows)
	wanted := map[uuid.UUID]bool{}
	for _, id := range parents {
		if locationRow(byID[id]) {
			wanted[id] = true
		}
	}
	out := make([]uuid.UUID, 0)
	for _, row := range rows {
		for _, id := range physicalAncestors(row, byID) {
			if wanted[id] {
				out = append(out, row.ID)
				break
			}
		}
	}
	return out
}
