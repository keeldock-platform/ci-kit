// Package seed implements the registry-only encrypted dependency seed contract.
package seed

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"

	"github.com/keeldock-platform/ci-kit/internal/config"
)

var ErrSecurity = errors.New("CACHE_SECURITY_STOP")

const MaxEnvelope = 16384
const MaxManifest = 16777216
const MaxOuter int64 = 1000020480
const MaxCiphertext int64 = 1000000000
const MaxExpanded int64 = 2000000000
const MaxCrate int64 = 256000000
const MaxMembers = 20001

// Canonical accepts the ASCII/integer subset of RFC 8785 used by seed-v1.
// Unsupported Unicode/floating-point identities refuse rather than silently changing their JCS.
func Canonical(raw []byte, limit int) ([]byte, error) {
	if config.ValidateJSON(raw, limit) != nil {
		return nil, ErrSecurity
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if decoder.Decode(&value) != nil || canonicalValue(value, 0) != nil {
		return nil, ErrSecurity
	}
	var output bytes.Buffer
	encoder := json.NewEncoder(&output)
	encoder.SetEscapeHTML(false)
	if encoder.Encode(value) != nil {
		return nil, ErrSecurity
	}
	return bytes.TrimSuffix(output.Bytes(), []byte("\n")), nil
}

func canonicalValue(value any, depth int) error {
	if depth > 8 {
		return ErrSecurity
	}
	switch value := value.(type) {
	case string:
		if len(value) > 4096 {
			return ErrSecurity
		}
		for _, character := range value {
			if character > 127 {
				return ErrSecurity
			}
		}
	case json.Number:
		number, err := strconv.ParseUint(string(value), 10, 53)
		if err != nil || strconv.FormatUint(number, 10) != string(value) {
			return ErrSecurity
		}
	case []any:
		for _, child := range value {
			if canonicalValue(child, depth+1) != nil {
				return ErrSecurity
			}
		}
	case map[string]any:
		for key, child := range value {
			if canonicalValue(key, depth+1) != nil || canonicalValue(child, depth+1) != nil {
				return ErrSecurity
			}
		}
	case nil, bool:
	default:
		return ErrSecurity
	}
	return nil
}

func encode(value any, limit int) ([]byte, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, ErrSecurity
	}
	return Canonical(raw, limit)
}
