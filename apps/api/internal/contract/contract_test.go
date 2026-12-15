package contract_test

import (
	"strings"
	"testing"

	"alsace.reeldev.jp/apps/api/internal/contract"
)

const specYAML = `
openapi: 3.1.0
info: {title: t, version: "1"}
paths:
  /items/{id}:
    get:
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Item"
        "304":
          description: not modified
        "404":
          $ref: "#/components/responses/Problem"
components:
  schemas:
    Item:
      type: object
      required: [id, name, state, updatedAt]
      additionalProperties: false
      properties:
        id: {type: integer}
        name: {type: string}
        state: {type: string, enum: [open, closed]}
        updatedAt: {type: [string, "null"], format: date-time}
        tags:
          type: array
          items: {type: string}
        labels:
          type: object
          additionalProperties: {type: string}
        legacy: {type: string, nullable: true}
    Problem:
      type: object
      required: [title]
      properties:
        title: {type: string}
      additionalProperties: true
  responses:
    Problem:
      description: error
      content:
        application/problem+json:
          schema:
            $ref: "#/components/schemas/Problem"
`

func spec(t *testing.T) *contract.Spec {
	t.Helper()
	s, err := contract.Parse([]byte(specYAML))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func validate(t *testing.T, status int, ct, body string) error {
	t.Helper()
	return spec(t).ValidateResponse("/items/{id}", "GET", status, ct, []byte(body))
}

func TestAcceptsConformingResponses(t *testing.T) {
	ok := []string{
		`{"id":1,"name":"a","state":"open","updatedAt":null}`,
		`{"id":1,"name":"a","state":"closed","updatedAt":"2026-12-03T10:00:00Z"}`,
		`{"id":1,"name":"a","state":"open","updatedAt":"2026-12-03T10:00:00.123456789+09:00","tags":["x"],"labels":{"k":"v"},"legacy":null}`,
	}
	for _, b := range ok {
		if err := validate(t, 200, "application/json", b); err != nil {
			t.Errorf("%s: %v", b, err)
		}
	}
	if err := validate(t, 304, "", ""); err != nil {
		t.Errorf("304: %v", err)
	}
	if err := validate(t, 404, "application/problem+json; charset=utf-8", `{"title":"x","extra":1}`); err != nil {
		t.Errorf("404(additionalProperties: true): %v", err)
	}
}

func TestRejectsNonConformingResponses(t *testing.T) {
	cases := map[string]struct {
		status int
		ct     string
		body   string
		want   string
	}{
		"必須項目の欠落":      {200, "application/json", `{"id":1,"name":"a","state":"open"}`, "updatedAt"},
		"契約に無い項目":      {200, "application/json", `{"id":1,"name":"a","state":"open","updatedAt":null,"secret":"x"}`, "契約に無い"},
		"型の違い(文字列)":    {200, "application/json", `{"id":"1","name":"a","state":"open","updatedAt":null}`, "型が違"},
		"型の違い(小数)":     {200, "application/json", `{"id":1.5,"name":"a","state":"open","updatedAt":null}`, "型が違"},
		"enum 外":       {200, "application/json", `{"id":1,"name":"a","state":"weird","updatedAt":null}`, "enum"},
		"日時の形式":        {200, "application/json", `{"id":1,"name":"a","state":"open","updatedAt":"yesterday"}`, "date-time"},
		"配列の要素の型":      {200, "application/json", `{"id":1,"name":"a","state":"open","updatedAt":null,"tags":[1]}`, "tags[0]"},
		"additionalProperties の型": {200, "application/json", `{"id":1,"name":"a","state":"open","updatedAt":null,"labels":{"k":1}}`, "labels.k"},
		"null 不可の項目に null": {200, "application/json", `{"id":1,"name":null,"state":"open","updatedAt":null}`, "$.name"},
		"契約に無いステータス":   {500, "application/json", `{}`, "契約に書かれていない"},
		"契約に無い Content-Type": {200, "text/plain", `{}`, "契約にありません"},
		"本文が JSON でない":    {200, "application/json", `not json`, "JSON"},
		"304 に本文":        {304, "application/json", `{"a":1}`, "本文があります"},
		"問題詳細の必須欠落":     {404, "application/problem+json", `{"detail":"x"}`, "title"},
	}
	for name, c := range cases {
		err := validate(t, c.status, c.ct, c.body)
		if err == nil {
			t.Errorf("%s: エラーになるべき", name)
			continue
		}
		if !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: エラーに %q を含むべき: %v", name, c.want, err)
		}
	}
}

func TestValidateSchemaByName(t *testing.T) {
	s := spec(t)
	if err := s.ValidateSchema("Problem", []byte(`{"title":"x"}`)); err != nil {
		t.Errorf("正しい本文: %v", err)
	}
	if err := s.ValidateSchema("Problem", []byte(`{}`)); err == nil {
		t.Error("必須欠落を検出すべき")
	}
	if err := s.ValidateSchema("Nope", []byte(`{}`)); err == nil {
		t.Error("未知のスキーマはエラー")
	}
}

func TestUnknownPathOrMethod(t *testing.T) {
	s := spec(t)
	if err := s.ValidateResponse("/nope", "GET", 200, "application/json", []byte(`{}`)); err == nil {
		t.Error("未知の path はエラー")
	}
	if err := s.ValidateResponse("/items/{id}", "POST", 200, "application/json", []byte(`{}`)); err == nil {
		t.Error("未知の method はエラー")
	}
}
