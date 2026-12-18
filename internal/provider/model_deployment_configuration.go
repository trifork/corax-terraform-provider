// Copyright Trifork 2025, 2026

package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"reflect"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

// errConfigurationUnknown means the configuration contains a value that is not known until apply.
var errConfigurationUnknown = errors.New("configuration contains values that are not known yet")

// configurationToAPI converts the dynamic `configuration` attribute to the JSON object sent to the API.
func configurationToAPI(configuration types.Dynamic) (map[string]any, error) {
	if configuration.IsUnknown() || configuration.IsUnderlyingValueUnknown() {
		return nil, errConfigurationUnknown
	}
	value, err := attrValueToGo(configuration.UnderlyingValue(), "configuration")
	if err != nil {
		return nil, err
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("configuration must be an object, e.g. { model_name = \"...\" }")
	}
	return object, nil
}

func attrValueToGo(value attr.Value, path string) (any, error) {
	if value == nil || value.IsNull() {
		return nil, fmt.Errorf("%s must not be null", path)
	}
	if value.IsUnknown() {
		return nil, errConfigurationUnknown
	}

	switch v := value.(type) {
	case basetypes.StringValue:
		return v.ValueString(), nil
	case basetypes.BoolValue:
		return v.ValueBool(), nil
	case basetypes.NumberValue:
		return numberToGo(v.ValueBigFloat(), path)
	case basetypes.Int64Value:
		return v.ValueInt64(), nil
	case basetypes.Float64Value:
		return v.ValueFloat64(), nil
	case basetypes.ListValue:
		return attrValuesToGo(v.Elements(), path)
	case basetypes.TupleValue:
		return attrValuesToGo(v.Elements(), path)
	case basetypes.SetValue:
		return attrValuesToGo(v.Elements(), path)
	case basetypes.MapValue:
		return attrMapToGo(v.Elements(), path)
	case basetypes.ObjectValue:
		return attrMapToGo(v.Attributes(), path)
	case basetypes.DynamicValue:
		return attrValueToGo(v.UnderlyingValue(), path)
	default:
		return nil, fmt.Errorf("%s has unsupported type %s", path, value.Type(context.Background()))
	}
}

func attrValuesToGo(elements []attr.Value, path string) ([]any, error) {
	result := make([]any, len(elements))
	for i, element := range elements {
		v, err := attrValueToGo(element, fmt.Sprintf("%s[%d]", path, i))
		if err != nil {
			return nil, err
		}
		result[i] = v
	}
	return result, nil
}

func attrMapToGo(elements map[string]attr.Value, path string) (map[string]any, error) {
	result := make(map[string]any, len(elements))
	for k, element := range elements {
		v, err := attrValueToGo(element, path+"."+k)
		if err != nil {
			return nil, err
		}
		result[k] = v
	}
	return result, nil
}

// numberToGo returns whole numbers as int64 so they are sent as `100`, not `100.0`. Other numbers
// are rounded to the nearest float64, which is how the API stores them.
func numberToGo(f *big.Float, path string) (any, error) {
	if i, accuracy := f.Int64(); accuracy == big.Exact {
		return i, nil
	}
	v, _ := f.Float64()
	if math.IsInf(v, 0) {
		return nil, fmt.Errorf("%s is too large to be stored", path)
	}
	return v, nil
}

// configurationFromAPI converts the API's configuration into a dynamic value, inferring types the
// same way Terraform does for literals: objects for JSON objects, tuples for JSON arrays.
func configurationFromAPI(configuration map[string]any) (types.Dynamic, error) {
	value, err := goToAttrValue(configuration)
	if err != nil {
		return types.DynamicNull(), err
	}
	return types.DynamicValue(value), nil
}

func goToAttrValue(value any) (attr.Value, error) {
	switch v := value.(type) {
	case nil:
		return types.DynamicNull(), nil
	case string:
		return types.StringValue(v), nil
	case bool:
		return types.BoolValue(v), nil
	case float64:
		return types.NumberValue(big.NewFloat(v)), nil
	case int64:
		return types.NumberValue(new(big.Float).SetInt64(v)), nil
	case []any:
		elemTypes := make([]attr.Type, len(v))
		elems := make([]attr.Value, len(v))
		for i, item := range v {
			elem, err := goToAttrValue(item)
			if err != nil {
				return nil, err
			}
			elemTypes[i], elems[i] = elem.Type(context.Background()), elem
		}
		tuple, diags := types.TupleValue(elemTypes, elems)
		return tuple, diagsToError(diags)
	case map[string]any:
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		attrTypes := make(map[string]attr.Type, len(v))
		attrs := make(map[string]attr.Value, len(v))
		for _, k := range keys {
			elem, err := goToAttrValue(v[k])
			if err != nil {
				return nil, err
			}
			attrTypes[k], attrs[k] = elem.Type(context.Background()), elem
		}
		object, diags := types.ObjectValue(attrTypes, attrs)
		return object, diagsToError(diags)
	default:
		return nil, fmt.Errorf("unsupported configuration value %v (%T)", value, value)
	}
}

func diagsToError(diags diag.Diagnostics) error {
	if diags.HasError() {
		return fmt.Errorf("%s: %s", diags[0].Summary(), diags[0].Detail())
	}
	return nil
}

// sameConfiguration reports whether the configured value and the API's value mean the same thing,
// ignoring type differences that JSON cannot express (tuple vs list, object vs map, int vs float).
func sameConfiguration(configured types.Dynamic, fromAPI map[string]any) bool {
	configuredGo, err := configurationToAPI(configured)
	if err != nil {
		return false
	}
	a, errA := normalizeJSON(configuredGo)
	b, errB := normalizeJSON(fromAPI)
	return errA == nil && errB == nil && reflect.DeepEqual(a, b)
}

func normalizeJSON(value any) (any, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	var normalized any
	return normalized, json.Unmarshal(raw, &normalized)
}

// upgradeConfigurationFromV0 converts schema v0's map(string) configuration to the dynamic value a
// literal `configuration = { ... }` block produces (an object of strings), so upgrading is a no-op plan.
func upgradeConfigurationFromV0(ctx context.Context, v0 types.Map) (types.Dynamic, diag.Diagnostics) {
	strs := make(map[string]string)
	diags := v0.ElementsAs(ctx, &strs, false)
	if diags.HasError() {
		return types.DynamicNull(), diags
	}
	values := make(map[string]any, len(strs))
	for k, v := range strs {
		values[k] = v
	}
	upgraded, err := configurationFromAPI(values)
	if err != nil {
		diags.AddError("State Upgrade Error", err.Error())
	}
	return upgraded, diags
}
