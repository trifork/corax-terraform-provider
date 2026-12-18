// Copyright Trifork 2025, 2026

package provider

import (
	"context"
	"errors"
	"math/big"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// hclObject builds what Terraform passes for a literal `{ ... }` block.
func hclObject(t *testing.T, attrs map[string]attr.Value) types.Dynamic {
	t.Helper()
	attrTypes := make(map[string]attr.Type, len(attrs))
	for k, v := range attrs {
		attrTypes[k] = v.Type(context.Background())
	}
	obj, diags := types.ObjectValue(attrTypes, attrs)
	if diags.HasError() {
		t.Fatalf("building object: %v", diags)
	}
	return types.DynamicValue(obj)
}

// terraformNumber decodes a number the way terraform-plugin-go does for non-float64 values.
func terraformNumber(t *testing.T, s string) types.Number {
	t.Helper()
	f, _, err := big.ParseFloat(s, 10, 512, big.ToNearestEven)
	if err != nil {
		t.Fatalf("parsing %q: %v", s, err)
	}
	return types.NumberValue(f)
}

// hclTuple builds what Terraform passes for a literal `["a", "b"]`.
func hclTuple(t *testing.T, items ...string) attr.Value {
	t.Helper()
	elemTypes := make([]attr.Type, len(items))
	elems := make([]attr.Value, len(items))
	for i, s := range items {
		elemTypes[i] = types.StringType
		elems[i] = types.StringValue(s)
	}
	tuple, diags := types.TupleValue(elemTypes, elems)
	if diags.HasError() {
		t.Fatalf("building tuple: %v", diags)
	}
	return tuple
}

func TestConfigurationToAPI(t *testing.T) {
	t.Run("converts strings, lists, numbers and bools", func(t *testing.T) {
		got, err := configurationToAPI(hclObject(t, map[string]attr.Value{
			"model_name": types.StringValue("stt"),
			"languages":  hclTuple(t, "da-DK", "en-US"),
			"max_tokens": types.NumberValue(big.NewFloat(100)),
			"streaming":  types.BoolValue(true),
		}))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := map[string]any{
			"model_name": "stt",
			"languages":  []any{"da-DK", "en-US"},
			"max_tokens": int64(100),
			"streaming":  true,
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %#v, want %#v", got, want)
		}
	})

	t.Run("accepts a map(string) value", func(t *testing.T) {
		m, _ := types.MapValue(types.StringType, map[string]attr.Value{"model_name": types.StringValue("stt")})
		got, err := configurationToAPI(types.DynamicValue(m))
		if err != nil || !reflect.DeepEqual(got, map[string]any{"model_name": "stt"}) {
			t.Fatalf("got %#v, err %v", got, err)
		}
	})

	t.Run("rejects a top level that is not an object", func(t *testing.T) {
		if _, err := configurationToAPI(types.DynamicValue(types.StringValue("x"))); err == nil {
			t.Fatal("expected error")
		}
	})

	t.Run("rejects null values", func(t *testing.T) {
		_, err := configurationToAPI(hclObject(t, map[string]attr.Value{"languages": types.StringNull()}))
		if err == nil {
			t.Fatal("expected error")
		}
	})

	t.Run("accepts Terraform-decoded decimals", func(t *testing.T) {
		got, err := configurationToAPI(hclObject(t, map[string]attr.Value{
			"a": terraformNumber(t, "0.7"),
			"b": terraformNumber(t, "0.1"),
			"c": terraformNumber(t, "100"),
		}))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := map[string]any{"a": 0.7, "b": 0.1, "c": int64(100)}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %#v, want %#v", got, want)
		}
	})

	t.Run("rounds over-precise decimals to the nearest float64", func(t *testing.T) {
		got, err := configurationToAPI(hclObject(t, map[string]attr.Value{"n": terraformNumber(t, "0.1000000000000000000001")}))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got["n"] != 0.1 {
			t.Fatalf("got %#v, want 0.1", got["n"])
		}
	})

	t.Run("rejects numbers too large for float64", func(t *testing.T) {
		for _, s := range []string{"1e400", "-1e400"} {
			_, err := configurationToAPI(hclObject(t, map[string]attr.Value{"n": terraformNumber(t, s)}))
			if err == nil {
				t.Fatalf("expected error for %s overflowing float64", s)
			}
		}
	})

	t.Run("rounds numbers too small for float64 to zero", func(t *testing.T) {
		got, err := configurationToAPI(hclObject(t, map[string]attr.Value{"n": terraformNumber(t, "1e-400")}))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got["n"] != float64(0) {
			t.Fatalf("got %#v, want 0", got["n"])
		}
	})

	t.Run("reports unknown values", func(t *testing.T) {
		_, err := configurationToAPI(hclObject(t, map[string]attr.Value{"model_name": types.StringUnknown()}))
		if !errors.Is(err, errConfigurationUnknown) {
			t.Fatalf("expected errConfigurationUnknown, got %v", err)
		}
	})
}

func TestConfigurationFromAPI(t *testing.T) {
	got, err := configurationFromAPI(map[string]any{
		"model_name": "stt",
		"languages":  []any{"da-DK", "en-US"},
		"streaming":  true,
		"max_tokens": float64(100),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	back, err := configurationToAPI(got)
	if err != nil {
		t.Fatalf("round trip: %v", err)
	}
	want := map[string]any{
		"model_name": "stt",
		"languages":  []any{"da-DK", "en-US"},
		"streaming":  true,
		"max_tokens": int64(100),
	}
	if !reflect.DeepEqual(back, want) {
		t.Fatalf("got %#v, want %#v", back, want)
	}
}

func TestSameConfiguration(t *testing.T) {
	planned := hclObject(t, map[string]attr.Value{
		"model_name": types.StringValue("stt"),
		"languages":  hclTuple(t, "da-DK", "en-US"),
	})

	if !sameConfiguration(planned, map[string]any{"languages": []any{"da-DK", "en-US"}, "model_name": "stt"}) {
		t.Fatal("expected tuple and API list with the same values to be equal")
	}
	if sameConfiguration(planned, map[string]any{"languages": []any{"da-DK"}, "model_name": "stt"}) {
		t.Fatal("expected different languages to be unequal")
	}
	if !sameConfiguration(
		hclObject(t, map[string]attr.Value{"max_tokens": types.NumberValue(big.NewFloat(100))}),
		map[string]any{"max_tokens": float64(100)},
	) {
		t.Fatal("expected equal numbers to be equal")
	}
	if !sameConfiguration(
		hclObject(t, map[string]attr.Value{"temperature": terraformNumber(t, "0.7")}),
		map[string]any{"temperature": 0.7},
	) {
		t.Fatal("expected Terraform-decoded decimal to equal the API's float64")
	}
}

func TestUpgradeConfigurationFromV0(t *testing.T) {
	v0, _ := types.MapValue(types.StringType, map[string]attr.Value{
		"model_name":  types.StringValue("stt"),
		"api_version": types.StringValue("2024-11-01"),
	})

	got, diags := upgradeConfigurationFromV0(context.Background(), v0)
	if diags.HasError() {
		t.Fatalf("unexpected error: %v", diags)
	}

	// A literal `configuration = { ... }` block in HCL is an object of strings.
	want := hclObject(t, map[string]attr.Value{
		"model_name":  types.StringValue("stt"),
		"api_version": types.StringValue("2024-11-01"),
	})
	if !got.Equal(want) {
		t.Fatalf("got %s, want %s", got, want)
	}
}
