package structured

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestRegisterBundleUsesDraft07InPrompt(t *testing.T) {
	bundle := []byte("{\"example\":{\"$schema\":\"http://json-schema.org/draft-07/schema#\",\"type\":\"object\",\"properties\":{\"name\":{\"type\":\"string\"}},\"required\":[\"name\"],\"additionalProperties\":false}}")
	if err := RegisterBundle(bundle); err != nil {
		t.Fatal(err)
	}
	prompt, err := PromptContract("example")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(prompt, "draft-07/schema#") || !strings.Contains(prompt, "additionalProperties") {
		t.Fatalf("prompt omitted Draft-07 contract: %s", prompt)
	}
	if _, err := Hash("example"); err != nil {
		t.Fatal(err)
	}
}

// TestCompactPromptKeepsStringWhitespaceAndRawHash 验证 Schema 仅去掉排版，原始指纹与字段校验独立保留。
func TestCompactPromptKeepsStringWhitespaceAndRawHash(t *testing.T) {
	const name = "compact_prompt_roundtrip"
	raw := []byte(`{
  "$schema":"http://json-schema.org/draft-07/schema#",
  "type":"object",
  "properties":{"word":{"enum":["two  words"]}},
  "required":["word"],"additionalProperties":false
}`)
	if err := RegisterJSON(name, raw); err != nil {
		t.Fatal(err)
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, raw); err != nil {
		t.Fatal(err)
	}
	prompt, err := PromptContract(name)
	if err != nil || !strings.HasSuffix(prompt, "JSON Schema:\n"+compact.String()) {
		t.Fatalf("prompt differs from registered schema: %v", err)
	}
	hash, err := Hash(name)
	if err != nil || hash != fmt.Sprintf("%x", sha256.Sum256(raw)) {
		t.Fatalf("hash changed %q %v", hash, err)
	}
	var v struct {
		Word string `json:"word"`
	}
	if err := Decode(name, `{"word":"two  words"}`, &v); err != nil {
		t.Fatal(err)
	}
	if err := Decode(name, `{"word":"two words"}`, &v); err == nil {
		t.Fatal("lost enum whitespace")
	}
}
