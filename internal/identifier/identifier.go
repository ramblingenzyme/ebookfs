// Package identifier keys a book's identifiers by scheme, whatever file format
// states them (adrs/0024-identifiers-keyed-by-scheme.md).
package identifier

import (
	"strconv"
	"strings"
)

// Set holds identifiers by scheme, such as isbn or doi.
type Set map[string]string

// Add keys value by the first of:
//   - a scheme in stated, unless it says urn, which only says the kind is in
//     the value;
//   - the URN namespace in the value itself, since urn:isbn: is as explicit as
//     a scheme saying isbn;
//   - fallback;
//   - the first of unknown, unknown-2, unknown-3 not taken.
//
// A scheme already taken keeps its value. An empty value is ignored.
func (s Set) Add(value, fallback string, stated ...string) {
	if value == "" {
		return
	}

	nid, rest, isURN := urnNID(value)

	scheme := s.scheme(nid, fallback, stated)
	if _, taken := s[scheme]; taken {
		return
	}

	// A urn: prefix that repeats the scheme is dropped. Under another scheme
	// it carries information, so it stays.
	if isURN && nid == scheme {
		value = rest
	}

	s[scheme] = value
}

func (s Set) scheme(nid, fallback string, stated []string) string {
	for _, scheme := range stated {
		if scheme = normalize(scheme); scheme != "" && scheme != "urn" {
			return scheme
		}
	}

	if nid != "" {
		return nid
	}

	if scheme := normalize(fallback); scheme != "" {
		return scheme
	}

	return s.unusedUnknown()
}

const unknown = "unknown"

// unusedUnknown numbers unnamed identifiers, so first-wins cannot drop a
// second one.
func (s Set) unusedUnknown() string {
	scheme := unknown
	for n := 2; ; n++ {
		if _, taken := s[scheme]; !taken {
			return scheme
		}

		scheme = unknown + "-" + strconv.Itoa(n)
	}
}

// normalize lowercases, since ISBN and isbn are one scheme.
func normalize(scheme string) string { return strings.ToLower(strings.TrimSpace(scheme)) }

// urnNID splits a URN into its namespace identifier and the rest. RFC 8141
// §2.1 makes the NID case-insensitive and §3.1 does the same for "urn", so
// both match any case and the NID is lowercased. The rest is returned as
// written.
func urnNID(value string) (nid, rest string, ok bool) {
	const prefix = "urn:"
	if len(value) < len(prefix) || !strings.EqualFold(value[:len(prefix)], prefix) {
		return "", "", false
	}

	nid, rest, ok = strings.Cut(value[len(prefix):], ":")
	if !ok || nid == "" || rest == "" {
		return "", "", false
	}

	return strings.ToLower(nid), rest, true
}
