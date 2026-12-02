package internal

import (
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"reflect"
	"strconv"
	"strings"
)

// Bind recursively binds data from a map to the fields of a target struct
// based on `config` tags.
func Bind(data map[string]any, target any) error {
	v := reflect.ValueOf(target)
	if v.Kind() != reflect.Ptr || v.IsNil() {
		return fmt.Errorf("target must be a non-nil pointer, got %T", target)
	}
	v = v.Elem()
	if v.Kind() != reflect.Struct {
		return fmt.Errorf("target pointer must point to a struct, got %s", v.Kind())
	}
	return bindFields(data, v, false)
}

func bindFields(data map[string]any, v reflect.Value, secret bool) error {
	for i := range v.NumField() {
		field := v.Type().Field(i)
		tag := field.Tag.Get("config")
		if tag == "" || !field.IsExported() {
			continue
		}

		value, found := lookup(data, strings.Split(tag, "."))
		required := isTruthy(field.Tag.Get("required"))
		if !found && required {
			return fmt.Errorf("missing required config key '%s' for field %s", tag, field.Name)
		}
		fv := v.Field(i)
		sensitive := secret || isTruthy(field.Tag.Get("secret"))
		if fv.Kind() == reflect.Struct || fv.Kind() == reflect.Ptr && fv.Type().Elem().Kind() == reflect.Struct {
			if value == nil && fv.Kind() == reflect.Ptr {
				continue
			}
			nested, ok := value.(map[string]any)
			if !ok && value != nil {
				return fmt.Errorf("type mismatch for field %s: expected map[string]any for nested struct, got %T", field.Name, value)
			}
			if fv.Kind() == reflect.Ptr {
				if fv.IsNil() {
					ptr := reflect.New(fv.Type().Elem())
					if err := bindFields(nested, ptr.Elem(), sensitive); err != nil {
						return fmt.Errorf("binding nested field %s: %w", field.Name, err)
					}
					fv.Set(ptr)
					continue
				}
				fv = fv.Elem()
			}
			if err := bindFields(nested, fv, sensitive); err != nil {
				return fmt.Errorf("binding nested field %s: %w", field.Name, err)
			}
			continue
		}

		if found {
			if err := assign(fv, value); err != nil {
				if sensitive {
					return fmt.Errorf("invalid value for secret field %s (expected %s)", field.Name, fv.Type())
				}
				return fmt.Errorf("error assigning value to field %s: %w", field.Name, err)
			}
		}
	}
	return nil
}

func lookup(data map[string]any, keys []string) (any, bool) {
	if len(keys) == 0 || data == nil {
		return nil, false
	}
	key := keys[0]
	val, ok := data[key]
	if !ok {
		return nil, false
	}

	if len(keys) == 1 {
		return val, true
	}

	if subdata, ok := val.(map[string]any); ok {
		return lookup(subdata, keys[1:])
	}

	return nil, false
}

func assign(field reflect.Value, value any) error {
	if value == nil {
		switch field.Kind() {
		case reflect.Ptr, reflect.Interface, reflect.Slice, reflect.Map, reflect.Chan, reflect.Func:
			if field.IsNil() {
				return nil
			}
		}
		return fmt.Errorf("cannot assign nil to field of type %s", field.Type())
	}

	input := reflect.ValueOf(value)
	number, isJSONNumber := value.(json.Number)
	switch field.Kind() {
	case reflect.String:
		if input.Kind() == reflect.String && !isJSONNumber {
			field.SetString(input.String())
			return nil
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		var n int64
		switch input.Kind() {
		case reflect.String:
			var err error
			if isJSONNumber {
				n, err = jsonInteger(number)
			} else {
				n, err = strconv.ParseInt(strings.TrimSpace(input.String()), 10, 64)
			}
			if err != nil {
				return fmt.Errorf("cannot convert string to int: %w", err)
			}
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			n = input.Int()
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			if input.Uint() > math.MaxInt64 {
				return fmt.Errorf("integer overflow assigning %d to %s", input.Uint(), field.Type())
			}
			n = int64(input.Uint())
		case reflect.Float32, reflect.Float64:
			f := input.Float()
			limit := math.Ldexp(1, field.Type().Bits()-1)
			if math.Trunc(f) != f || f < -limit || f >= limit {
				return fmt.Errorf("cannot assign %v to %s", f, field.Type())
			}
			n = int64(f)
		default:
			return fmt.Errorf("type mismatch: cannot assign %T to %s", value, field.Type())
		}
		if field.OverflowInt(n) {
			return fmt.Errorf("integer overflow assigning %d to %s", n, field.Type())
		}
		field.SetInt(n)
		return nil
	case reflect.Float32, reflect.Float64:
		var n float64
		switch input.Kind() {
		case reflect.String:
			var err error
			n, err = strconv.ParseFloat(strings.TrimSpace(input.String()), field.Type().Bits())
			if err != nil {
				return fmt.Errorf("cannot convert string to float: %w", err)
			}
		case reflect.Float32, reflect.Float64:
			n = input.Float()
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			n = float64(input.Int())
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			n = float64(input.Uint())
		default:
			return fmt.Errorf("type mismatch: cannot assign %T to %s", value, field.Type())
		}
		if field.OverflowFloat(n) {
			return fmt.Errorf("float overflow assigning %v to %s", n, field.Type())
		}
		field.SetFloat(n)
		return nil
	case reflect.Bool:
		if input.Kind() == reflect.Bool {
			field.SetBool(input.Bool())
			return nil
		}
		if input.Kind() == reflect.String && !isJSONNumber {
			switch input.String() {
			case "true", "1", "yes", "y":
				field.SetBool(true)
				return nil
			case "false", "0", "no", "n":
				field.SetBool(false)
				return nil
			}
			return fmt.Errorf("cannot convert string '%s' to bool", input.String())
		}
	}
	return fmt.Errorf("type mismatch: cannot assign %T to %s", value, field.Type())
}

func jsonInteger(number json.Number) (int64, error) {
	if n, err := number.Int64(); err == nil {
		return n, nil
	}
	// Filter out extreme exponents before doing exact arithmetic.
	approx, err := number.Float64()
	if err == nil && approx == 0 {
		mantissa, _, _ := strings.Cut(strings.ToLower(number.String()), "e")
		if strings.Trim(mantissa, "-.0") == "" {
			return 0, nil
		}
	}
	if err == nil && approx != 0 {
		if n, ok := new(big.Rat).SetString(number.String()); ok && n.IsInt() && n.Num().IsInt64() {
			return n.Num().Int64(), nil
		}
	}
	return 0, fmt.Errorf("%s is not an in-range integer", number)
}

// isTruthy returns true if the provided string represents a truthy value.
// Accepts: "true", "1", "yes", "y", "on" (case-insensitive).
func isTruthy(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "true", "1", "yes", "y", "on":
		return true
	default:
		return false
	}
}
