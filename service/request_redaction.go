package service

import (
	"bytes"
	"encoding/json"
	"io"
	"regexp"
	"sort"
	"strings"
	"sync"

	"NewAPI-Gateway/common"
)

const redactedValue = "[REDACTED]"

var (
	privateKeyBlockPattern  = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----[\s\S]*?-----END [A-Z0-9 ]*PRIVATE KEY-----`)
	databasePasswordPattern = regexp.MustCompile(`(?i)(://[^:/@\s]+:)[^@/\s]+(@)`)
	bearerTokenPattern      = regexp.MustCompile(`(?i)(\bBearer\s+)[A-Za-z0-9._~+/=-]+`)
	credentialLabelPrefix   = `\b(?:password|passwd|pwd|passphrase|secret|api[_-]?key|access[_-]?token|refresh[_-]?token|auth[_-]?token|client[_-]?secret|private[_-]?key|authorization|token)\b\s*[:=]\s*`
	credentialJSONDouble    = regexp.MustCompile(`(?i)(` + credentialLabelPrefix + `)"[^"]*"`)
	credentialJSONSingle    = regexp.MustCompile(`(?i)(` + credentialLabelPrefix + `)'[^']*'`)
	credentialTextPattern   = regexp.MustCompile(`(?i)(` + credentialLabelPrefix + `)[^\s,;&"'{}\[\]]+`)
	knownSecretPatterns     = []*regexp.Regexp{
		regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{20,}\b`),
		regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,})\b`),
		regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{20,}\b`),
		regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{10,}\b`),
		regexp.MustCompile(`\bAIza[A-Za-z0-9_-]{35}\b`),
		regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`),
		regexp.MustCompile(`\bya29\.[A-Za-z0-9_-]{50,}\b`),
		regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}(?:\.[A-Za-z0-9_-]{10,})?\b`),
	}
)

var sensitiveCredentialFieldNames = map[string]struct{}{
	"password": {}, "passwd": {}, "pwd": {}, "passphrase": {}, "secret": {},
	"clientsecret": {}, "apikey": {}, "accesstoken": {}, "refreshtoken": {},
	"authtoken": {}, "authorization": {}, "proxyauthorization": {}, "xapikey": {},
	"token": {}, "privatekey": {}, "credentials": {}, "credential": {},
	"awssecretaccesskey": {}, "secretaccesskey": {}, "secretkey": {},
}

var customRedactionPatternCache struct {
	sync.RWMutex
	terms   string
	pattern *regexp.Regexp
}

func redactLLMRequestBody(body []byte, configuredTerms string) []byte {
	if len(body) == 0 {
		return body
	}

	customPattern := customRedactionPattern(configuredTerms)
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()

	var payload any
	if err := decoder.Decode(&payload); err == nil {
		var trailing any
		if err := decoder.Decode(&trailing); err == io.EOF {
			if _, changed := redactJSONValue(payload, customPattern); !changed {
				return body
			}
			if redacted, err := json.Marshal(payload); err == nil {
				return redacted
			}
		}
	}

	redacted, changed := redactLLMText(string(body), customPattern)
	if !changed {
		return body
	}
	return []byte(redacted)
}

func redactConfiguredLLMRequestBody(body []byte) []byte {
	common.OptionMapRWMutex.RLock()
	enabled := strings.EqualFold(strings.TrimSpace(common.OptionMap["LLMRequestRedactionEnabled"]), "true")
	terms := common.OptionMap["LLMRedactionWords"]
	common.OptionMapRWMutex.RUnlock()
	if !enabled {
		return body
	}
	return redactLLMRequestBody(body, terms)
}

func redactJSONValue(value any, customPattern *regexp.Regexp) (any, bool) {
	switch typed := value.(type) {
	case map[string]any:
		changed := false
		for key, fieldValue := range typed {
			if _, isText := fieldValue.(string); isSensitiveCredentialField(key) && isText {
				typed[key] = redactedValue
				changed = true
				continue
			}
			updated, fieldChanged := redactJSONValue(fieldValue, customPattern)
			if fieldChanged {
				typed[key] = updated
				changed = true
			}
		}
		return typed, changed
	case []any:
		changed := false
		for index, item := range typed {
			updated, itemChanged := redactJSONValue(item, customPattern)
			if itemChanged {
				typed[index] = updated
				changed = true
			}
		}
		return typed, changed
	case string:
		redacted, changed := redactLLMText(typed, customPattern)
		return redacted, changed
	default:
		return value, false
	}
}

func isSensitiveCredentialField(key string) bool {
	var normalized strings.Builder
	for _, character := range strings.ToLower(key) {
		if character != '_' && character != '-' && character != '.' {
			normalized.WriteRune(character)
		}
	}
	_, ok := sensitiveCredentialFieldNames[normalized.String()]
	return ok
}

func redactLLMText(text string, customPattern *regexp.Regexp) (string, bool) {
	redacted := text
	if next := privateKeyBlockPattern.ReplaceAllString(redacted, redactedValue); next != redacted {
		redacted = next
	}
	if next := bearerTokenPattern.ReplaceAllString(redacted, "$1"+redactedValue); next != redacted {
		redacted = next
	}
	if next := credentialJSONDouble.ReplaceAllString(redacted, "$1\""+redactedValue+"\""); next != redacted {
		redacted = next
	}
	if next := credentialJSONSingle.ReplaceAllString(redacted, "$1'"+redactedValue+"'"); next != redacted {
		redacted = next
	}
	if next := credentialTextPattern.ReplaceAllString(redacted, "$1"+redactedValue); next != redacted {
		redacted = next
	}
	if next := databasePasswordPattern.ReplaceAllString(redacted, "$1"+redactedValue+"$2"); next != redacted {
		redacted = next
	}
	for _, pattern := range knownSecretPatterns {
		if next := pattern.ReplaceAllString(redacted, redactedValue); next != redacted {
			redacted = next
		}
	}
	if customPattern != nil {
		if next := customPattern.ReplaceAllString(redacted, redactedValue); next != redacted {
			redacted = next
		}
	}
	return redacted, redacted != text
}

func customRedactionPattern(terms string) *regexp.Regexp {
	customRedactionPatternCache.RLock()
	if customRedactionPatternCache.terms == terms {
		pattern := customRedactionPatternCache.pattern
		customRedactionPatternCache.RUnlock()
		return pattern
	}
	customRedactionPatternCache.RUnlock()

	pattern := compileCustomRedactionPattern(terms)
	customRedactionPatternCache.Lock()
	if customRedactionPatternCache.terms != terms {
		customRedactionPatternCache.terms = terms
		customRedactionPatternCache.pattern = pattern
	} else {
		pattern = customRedactionPatternCache.pattern
	}
	customRedactionPatternCache.Unlock()
	return pattern
}

func compileCustomRedactionPattern(terms string) *regexp.Regexp {
	uniqueTerms := make(map[string]string)
	for _, term := range strings.Split(terms, "\n") {
		term = strings.TrimSpace(term)
		if term == "" {
			continue
		}
		key := strings.ToLower(term)
		uniqueTerms[key] = term
	}
	if len(uniqueTerms) == 0 {
		return nil
	}

	values := make([]string, 0, len(uniqueTerms))
	for _, term := range uniqueTerms {
		values = append(values, term)
	}
	sort.Slice(values, func(i, j int) bool {
		return len(values[i]) > len(values[j])
	})

	quoted := make([]string, 0, len(values))
	for _, term := range values {
		quoted = append(quoted, regexp.QuoteMeta(term))
	}
	return regexp.MustCompile(`(?i)(?:` + strings.Join(quoted, "|") + `)`)
}
