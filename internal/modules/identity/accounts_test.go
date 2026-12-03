package identity

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestProfileAddress(t *testing.T) {
	for _, field := range []struct{ json, column string }{{"provinceCity", "province_city"}, {"wardCommune", "ward_commune"}, {"specificAddress", "specific_address"}} {
		t.Run(field.json, func(t *testing.T) {
			for _, tc := range []struct {
				name, body    string
				self, invalid bool
				want          any
			}{
				{name: "trim", body: `{"provinceCity":"  Thành phố Hồ Chí Minh  "}`, want: "Thành phố Hồ Chí Minh"},
				{name: "null", body: `{"provinceCity":null}`},
				{name: "blank", body: `{"provinceCity":"   "}`},
				{name: "omitted", body: `{"fullName":"Fixture User"}`},
				{name: "nonstring", body: `{"provinceCity":123}`, invalid: true},
				{name: "self", body: `{"provinceCity":"Gia Lai"}`, self: true, invalid: true},
				{name: "length_limit", body: `{"provinceCity":"` + strings.Repeat("ắ", 500) + `"}`, want: strings.Repeat("ắ", 500)},
				{name: "too_long", body: `{"provinceCity":"` + strings.Repeat("ắ", 501) + `"}`, invalid: true},
			} {
				t.Run(tc.name, func(t *testing.T) {
					var patch map[string]json.RawMessage
					if err := json.Unmarshal([]byte(strings.ReplaceAll(tc.body, "provinceCity", field.json)), &patch); err != nil {
						t.Fatal(err)
					}
					changes, err := profileChanges(patch, tc.self)
					if tc.invalid {
						if err == nil {
							t.Fatal("invalid province/city was accepted")
						}
						return
					}
					if err != nil {
						t.Fatal(err)
					}
					value, present := changes[field.column]
					if tc.name == "omitted" {
						if present {
							t.Fatal("omitted province/city would overwrite existing data")
						}
						return
					}
					if !present || value != tc.want {
						t.Fatalf("province/city = %v, present=%v, want %v", value, present, tc.want)
					}
				})
			}
		})
	}
}
