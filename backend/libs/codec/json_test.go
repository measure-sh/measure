package codec

import (
	"testing"
)

func TestMarshalJSONUnescaped(t *testing.T) {
	got, err := MarshalJSONUnescaped(map[string]string{"url": "https://example.com/?a=1&b=2", "frame": "Foo.<init>"})
	if err != nil {
		t.Fatalf("MarshalJSONUnescaped: %v", err)
	}
	want := `{"frame":"Foo.<init>","url":"https://example.com/?a=1&b=2"}`
	if string(got) != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
