package dalgo2ghingitdb

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/ingitdb/ingitdb-go/ingitdb"
)

func TestJSONRecordEncodingPreservesLegacyBytes(t *testing.T) {
	for _, data := range []map[string]any{
		nil,
		{},
		{
			"z": []string(nil), "a": map[string]string(nil), "html": "<value>&", "invalidUTF8": string([]byte{0xff}),
			"raw": json.RawMessage(`{"value":9007199254740993}`),
			"zero": struct {
				Enabled bool      `json:"enabled,omitempty"`
				At      time.Time `json:"at,omitempty"`
			}{},
		},
	} {
		want, err := json.MarshalIndent(data, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		want = append(want, '\n')
		got, err := encodeRecordContent(data, ingitdb.RecordFormatJSON)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("record bytes = %q, legacy = %q", got, want)
		}
	}
}
