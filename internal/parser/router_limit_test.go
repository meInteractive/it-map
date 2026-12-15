package parser

import (
	"encoding/json"
	"itmap/internal/integrations/aihttp"
	"testing"
)

func TestFreeRouterLimit(t *testing.T) {
	fields := map[string]json.RawMessage{"free": json.RawMessage("true")}
	err := &aihttp.Error{Code: "provider_429", ProviderStatus: 429}
	for i, prices := range []string{`{"prompt":0,"completion":0,"request":0}`, `{"prompt":0,"completion":0}`, `{"prompt":0,"completion":0,"request":1}`, `{"prompt":null,"completion":0,"request":0}`} {
		fields["payload"] = json.RawMessage(`{"provider":{"max_price":` + prices + `}}`)
		if freeRouterLimit(fields, err) != (i == 0) || freeRouterLimit(fields, &aihttp.Error{Code: "provider_429", ProviderStatus: 502}) {
			t.Fatal(i)
		}
	}
}
