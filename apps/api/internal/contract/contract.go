// Package contract は、api/openapi.yaml(契約)に対して、実装の応答を検証する。
// テストからだけ使う。本番のコードから import しないこと。
//
// 検証すること:
//   - その path / method / ステータスが契約に書かれているか
//   - Content-Type が契約にあるか
//   - 本文の JSON が、スキーマ(型・required・enum・date-time)に合うか
//   - 契約に書かれていない項目が、応答に混ざっていないか(厳密)
//
// OpenAPI の全機能は扱わない。このリポジトリの契約で使う範囲(型、required、properties、
// additionalProperties、items、enum、format: date-time、$ref、nullable / 型の配列)だけに対応する。
package contract

import (
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"os"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Spec は読み込んだ OpenAPI 文書。
type Spec struct{ root map[string]any }

func Load(path string) (*Spec, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(b)
}

func Parse(b []byte) (*Spec, error) {
	var root map[string]any
	if err := yaml.Unmarshal(b, &root); err != nil {
		return nil, err
	}
	if root == nil {
		return nil, errors.New("空の OpenAPI 文書です")
	}
	return &Spec{root: root}, nil
}

func get(v any, keys ...string) (any, bool) {
	for _, k := range keys {
		m, ok := v.(map[string]any)
		if !ok {
			return nil, false
		}
		if v, ok = m[k]; !ok {
			return nil, false
		}
	}
	return v, true
}

// resolve は $ref("#/components/...")をたどる。
func (s *Spec) resolve(v any) (any, error) {
	for i := 0; i < 10; i++ {
		m, ok := v.(map[string]any)
		if !ok {
			return v, nil
		}
		ref, ok := m["$ref"].(string)
		if !ok {
			return v, nil
		}
		if !strings.HasPrefix(ref, "#/") {
			return nil, fmt.Errorf("未対応の $ref です: %s", ref)
		}
		next, ok := get(s.root, strings.Split(ref[2:], "/")...)
		if !ok {
			return nil, fmt.Errorf("$ref が解決できません: %s", ref)
		}
		v = next
	}
	return nil, errors.New("$ref が深すぎます(循環の可能性)")
}

// ValidateResponse は、path(契約のテンプレート表記。例: /api/v1/pages/{slug})・method・
// ステータスの応答として、contentType と body が契約に合うかを検証する。
func (s *Spec) ValidateResponse(path, method string, status int, contentType string, body []byte) error {
	where := fmt.Sprintf("%s %s → %d", strings.ToUpper(method), path, status)

	resp, ok := get(s.root, "paths", path, strings.ToLower(method), "responses", strconv.Itoa(status))
	if !ok {
		resp, ok = get(s.root, "paths", path, strings.ToLower(method), "responses", "default")
	}
	if !ok {
		return fmt.Errorf("%s: 契約に書かれていないステータスです", where)
	}
	resp, err := s.resolve(resp)
	if err != nil {
		return fmt.Errorf("%s: %w", where, err)
	}

	content, hasContent := get(resp, "content")
	if !hasContent {
		if len(body) != 0 {
			return fmt.Errorf("%s: 契約では本文なしですが、本文があります", where)
		}
		return nil
	}

	mt, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return fmt.Errorf("%s: Content-Type %q が読めません", where, contentType)
	}
	media, ok := get(content, mt)
	if !ok {
		return fmt.Errorf("%s: Content-Type %q が契約にありません", where, mt)
	}
	schema, _ := get(media, "schema")
	if err := s.validateBody(schema, body); err != nil {
		return fmt.Errorf("%s: %w", where, err)
	}
	return nil
}

// ValidateSchema は、components.schemas.<name> に対して本文を検証する。
// 特定の path に紐づかない応答(404 など)の検証に使う。
func (s *Spec) ValidateSchema(name string, body []byte) error {
	schema, ok := get(s.root, "components", "schemas", name)
	if !ok {
		return fmt.Errorf("スキーマ %q が契約にありません", name)
	}
	return s.validateBody(schema, body)
}

func (s *Spec) validateBody(schema any, body []byte) error {
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		return fmt.Errorf("本文が JSON ではありません: %w", err)
	}
	return s.validate(schema, v, "$")
}

func typeNames(t any) []string {
	switch x := t.(type) {
	case string:
		return []string{x}
	case []any:
		var out []string
		for _, e := range x {
			if str, ok := e.(string); ok {
				out = append(out, str)
			}
		}
		return out
	}
	return nil
}

func isType(name string, v any) bool {
	switch name {
	case "object":
		_, ok := v.(map[string]any)
		return ok
	case "array":
		_, ok := v.([]any)
		return ok
	case "string":
		_, ok := v.(string)
		return ok
	case "boolean":
		_, ok := v.(bool)
		return ok
	case "number":
		_, ok := v.(float64)
		return ok
	case "integer":
		f, ok := v.(float64)
		return ok && f == float64(int64(f))
	case "null":
		return v == nil
	}
	return false
}

func typeOf(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case map[string]any:
		return "object"
	case []any:
		return "array"
	case string:
		return "string"
	case bool:
		return "boolean"
	case float64:
		return "number"
	}
	return fmt.Sprintf("%T", v)
}

func (s *Spec) validate(schema, v any, at string) error {
	schema, err := s.resolve(schema)
	if err != nil {
		return fmt.Errorf("%s: %w", at, err)
	}
	sm, ok := schema.(map[string]any)
	if !ok {
		return fmt.Errorf("%s: スキーマが読めません", at)
	}

	if types := typeNames(sm["type"]); len(types) > 0 {
		matched := false
		for _, t := range types {
			if isType(t, v) {
				matched = true
				break
			}
		}
		if !matched && v == nil && sm["nullable"] == true { // OpenAPI 3.0 形式
			matched = true
		}
		if !matched {
			return fmt.Errorf("%s: 型が違います(契約: %s、実際: %s)", at, strings.Join(types, " | "), typeOf(v))
		}
	}

	if enum, ok := sm["enum"].([]any); ok {
		found := false
		for _, e := range enum {
			if reflect.DeepEqual(e, v) {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("%s: 値 %v は enum %v にありません", at, v, enum)
		}
	}

	if f, _ := sm["format"].(string); f == "date-time" {
		if str, ok := v.(string); ok {
			if _, err := time.Parse(time.RFC3339, str); err != nil {
				return fmt.Errorf("%s: date-time(RFC 3339)ではありません: %q", at, str)
			}
		}
	}

	switch val := v.(type) {
	case map[string]any:
		return s.validateObject(sm, val, at)
	case []any:
		if items, ok := sm["items"]; ok {
			for i, e := range val {
				if err := s.validate(items, e, fmt.Sprintf("%s[%d]", at, i)); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (s *Spec) validateObject(sm map[string]any, val map[string]any, at string) error {
	props, _ := sm["properties"].(map[string]any)

	if req, ok := sm["required"].([]any); ok {
		for _, r := range req {
			name, _ := r.(string)
			if _, ok := val[name]; !ok {
				return fmt.Errorf("%s: 必須の項目 %q がありません", at, name)
			}
		}
	}

	keys := make([]string, 0, len(val))
	for k := range val {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, k := range keys {
		path := at + "." + k
		if ps, ok := props[k]; ok {
			if err := s.validate(ps, val[k], path); err != nil {
				return err
			}
			continue
		}
		// 契約に無い項目。additionalProperties の指定が無ければ、契約違反として扱う(厳密)。
		switch a := sm["additionalProperties"].(type) {
		case bool:
			if !a {
				return fmt.Errorf("%s: 契約に無い項目です", path)
			}
		case map[string]any:
			if err := s.validate(a, val[k], path); err != nil {
				return err
			}
		default:
			return fmt.Errorf("%s: 契約に無い項目です", path)
		}
	}
	return nil
}
