package codec

import (
	"bytes"
	"encoding/json"
)

// MarshalJSONUnescaped encodes v without escaping &, <, or >, preserving URLs and
// other text as written.
func MarshalJSONUnescaped(v any) ([]byte, error) {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(v); err != nil {
		return nil, err
	}
	// Encode ends its output with a newline.
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}
