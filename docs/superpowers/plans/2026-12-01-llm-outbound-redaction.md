# LLM Outbound Request Redaction Implementation Plan

> **For agentic workers:** Execute the steps inline in order and run the listed verification commands.

**Goal:** Add an opt-in outbound request redaction layer for common credentials and administrator-defined exact terms, with trace requests storing the redacted body and response bytes recorded as received.

**Architecture:** Add a focused service helper that recursively redacts JSON string values and falls back to text redaction for non-JSON bodies. Read the independent enable switch and custom terms from the existing option map, apply redaction after route transformations and before creating the recorder or upstream request, and expose both settings in system settings.

**Tech Stack:** Go, Gin, GORM option map, React.

---

### Task 1: Add and test request-body redaction

**Files:**
- Create `service/request_redaction.go`
- Create `service/request_redaction_test.go`
- Modify `model/option.go`
- Modify `model/option_test.go`
- Modify `controller/option.go`
- Create `controller/option_redaction_test.go`

- [x] Add default option-map entries for `LLMRequestRedactionEnabled` and `LLMRedactionWords`.
- [x] Validate the word list at the option endpoint, allowing at most 500 non-empty lines, 256 bytes per term, and 64 KiB total.
- [x] Implement a redactor that preserves unchanged bodies byte-for-byte, preserves JSON keys and numbers, masks credential-named JSON values, and masks labelled credentials, common token formats, private-key blocks, database URL passwords, and configured literal terms in strings.
- [x] Add tests for JSON nesting and key preservation, labelled text credentials, common tokens, private keys, database URLs, custom case-insensitive terms, empty terms, malformed JSON, and unchanged payloads.
- [x] Run the feature and related package tests.

### Task 2: Apply redaction in relay and add runtime coverage

**Files:**
- Modify `service/proxy.go`
- Modify `service/proxy_system_prompt_test.go` or create `service/proxy_redaction_test.go`
- Modify `service/request_recorder_test.go` if needed

- [x] After all route body transformations and system-reminder handling, read the enable switch and terms from `common.OptionMap` under its read lock and redact `bodyBytes` when enabled.
- [x] Ensure recorder creation, upstream request construction, and retry attempts use the redacted body. Run request risk scanning against the in-memory original while persisting only the redacted request. Preserve response forwarding and trace capture in their current raw form.
- [x] Add an HTTP relay test proving the upstream receives redacted content, the request trace contains the redacted request, and the response body is recorded as received.
- [x] Run the focused relay tests and `go test ./service`.

### Task 3: Expose settings and verify the feature

**Files:**
- Modify `web/src/components/SystemSetting.js`

- [x] Add an independent redaction checkbox, custom-term textarea, save action, and concise help text under audit settings.
- [x] Keep the checkbox default off and do not couple it to `LLMTraceEnabled`.
- [x] Run related Go package tests and the frontend production build command defined in `web/package.json`.
- [x] Review the final diff to verify outbound request redaction and raw response forwarding and trace capture.
