package spec

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	osf "github.com/ifokeev/open-software-factory"
)

const (
	schemaTableBeginPrefix = "<!-- BEGIN:SCHEMA_TABLE "
	schemaTableBeginSuffix = " -->"
	schemaTableEndTag      = "<!-- END:SCHEMA_TABLE -->"
)

// RenderSchemaTable generates a deterministic GFM Markdown table summarizing top-level
// properties, types/enums, required/conditional rules, and descriptions from schemas/<schemaName>.
func RenderSchemaTable(schemaName string) (string, error) {
	cleanName := filepath.Base(strings.TrimSpace(schemaName))
	raw, err := osf.SchemasFS.ReadFile("schemas/" + cleanName)
	if err != nil {
		return "", fmt.Errorf("read embedded schema %q: %w", schemaName, err)
	}

	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return "", fmt.Errorf("parse schema %q: %w", schemaName, err)
	}

	propOrder, err := orderedTopLevelPropertyNames(raw)
	if err != nil {
		return "", fmt.Errorf("order schema properties for %q: %w", schemaName, err)
	}

	props, _ := doc["properties"].(map[string]any)
	defs, _ := doc["$defs"].(map[string]any)

	reqSet := make(map[string]bool)
	for _, r := range toStringSlice(doc["required"]) {
		reqSet[r] = true
	}
	condReq := collectConditionalRequired(doc["allOf"])

	var b strings.Builder
	b.WriteString("| Key | Type / Values | Required | Description |\n")
	b.WriteString("| --- | --- | --- | --- |")

	for _, key := range propOrder {
		rawProp, ok := props[key].(map[string]any)
		if !ok {
			continue
		}
		prop := resolveSchemaRef(rawProp, defs)
		typeStr := formatSchemaType(prop, defs)
		reqStr := formatRequired(key, reqSet, condReq)
		descStr := formatDescription(rawProp, prop)

		b.WriteByte('\n')
		b.WriteString("| `")
		b.WriteString(escapeTableCell(key))
		b.WriteString("` | ")
		b.WriteString(escapeTableCell(typeStr))
		b.WriteString(" | ")
		b.WriteString(escapeTableCell(reqStr))
		b.WriteString(" | ")
		b.WriteString(escapeTableCell(descStr))
		b.WriteString(" |")
	}

	return b.String(), nil
}

// SyncMarkdownSchemaTables rewrites every fenced `<!-- BEGIN:SCHEMA_TABLE <name> -->` section
// inside content using RenderSchemaTable. Works reliably for empty or populated fences.
func SyncMarkdownSchemaTables(content string) (string, bool, error) {
	var b strings.Builder
	cursor := 0
	foundAny := false

	for {
		beginRel := strings.Index(content[cursor:], schemaTableBeginPrefix)
		if beginRel < 0 {
			b.WriteString(content[cursor:])
			break
		}
		foundAny = true
		beginIdx := cursor + beginRel
		b.WriteString(content[cursor:beginIdx])

		nameStart := beginIdx + len(schemaTableBeginPrefix)
		suffixRel := strings.Index(content[nameStart:], schemaTableBeginSuffix)
		if suffixRel < 0 {
			return "", false, fmt.Errorf("unterminated SCHEMA_TABLE begin marker at offset %d", beginIdx)
		}
		schemaName := strings.TrimSpace(content[nameStart : nameStart+suffixRel])
		openEndIdx := nameStart + suffixRel + len(schemaTableBeginSuffix)
		openTag := content[beginIdx:openEndIdx]

		endRel := strings.Index(content[openEndIdx:], schemaTableEndTag)
		if endRel < 0 {
			return "", false, fmt.Errorf("missing %q after SCHEMA_TABLE %q", schemaTableEndTag, schemaName)
		}
		endIdx := openEndIdx + endRel

		if nestedRel := strings.Index(content[openEndIdx:endIdx], schemaTableBeginPrefix); nestedRel >= 0 {
			return "", false, fmt.Errorf("nested SCHEMA_TABLE begin marker before closing tag for %q", schemaName)
		}

		table, err := RenderSchemaTable(schemaName)
		if err != nil {
			return "", false, err
		}

		b.WriteString(openTag)
		b.WriteByte('\n')
		b.WriteString(table)
		b.WriteByte('\n')
		b.WriteString(schemaTableEndTag)
		cursor = endIdx + len(schemaTableEndTag)
	}

	if !foundAny {
		return content, false, nil
	}
	updated := b.String()
	return updated, updated != content, nil
}

// SyncRepoSchemaDocs finds all Markdown files under repoRoot (docs/, README.md, template/)
// containing SCHEMA_TABLE fences. When write is true, updated content is written to disk.
// Returns sorted repo-relative paths of files that changed (or are out of sync when write is false).
func SyncRepoSchemaDocs(repoRoot string, write bool) ([]string, error) {
	absRoot, err := filepath.Abs(repoRoot)
	if err != nil {
		return nil, err
	}

	var mdFiles []string
	err = filepath.WalkDir(absRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "node_modules" || name == ".terraform" || name == "bin" || name == "dist" {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(strings.ToLower(d.Name()), ".md") {
			mdFiles = append(mdFiles, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(mdFiles)

	var changedFiles []string
	for _, p := range mdFiles {
		raw, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		if !bytes.Contains(raw, []byte(schemaTableBeginPrefix)) {
			continue
		}
		updated, changed, err := SyncMarkdownSchemaTables(string(raw))
		if err != nil {
			rel, _ := filepath.Rel(absRoot, p)
			return nil, fmt.Errorf("%s: %w", filepath.ToSlash(rel), err)
		}
		if !changed {
			continue
		}
		rel, err := filepath.Rel(absRoot, p)
		if err != nil {
			return nil, err
		}
		changedFiles = append(changedFiles, filepath.ToSlash(rel))
		if write {
			if err := os.WriteFile(p, []byte(updated), 0o644); err != nil {
				return nil, fmt.Errorf("write %s: %w", rel, err)
			}
		}
	}
	return changedFiles, nil
}

func orderedTopLevelPropertyNames(rawJSON []byte) ([]string, error) {
	dec := json.NewDecoder(bytes.NewReader(rawJSON))
	tok, err := dec.Token()
	if err != nil || tok != json.Delim('{') {
		return nil, fmt.Errorf("expected top-level JSON object")
	}

	var keys []string
	for dec.More() {
		kTok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, ok := kTok.(string)
		if !ok {
			return nil, fmt.Errorf("expected object key, got %T", kTok)
		}
		if key != "properties" {
			if err := skipJSONValue(dec); err != nil {
				return nil, err
			}
			continue
		}
		openTok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		if openTok != json.Delim('{') {
			return nil, fmt.Errorf("expected properties object")
		}
		for dec.More() {
			pkTok, err := dec.Token()
			if err != nil {
				return nil, err
			}
			pk, ok := pkTok.(string)
			if !ok {
				return nil, fmt.Errorf("expected property key, got %T", pkTok)
			}
			keys = append(keys, pk)
			if err := skipJSONValue(dec); err != nil {
				return nil, err
			}
		}
		if _, err := dec.Token(); err != nil { // closing '}'
			return nil, err
		}
	}
	return keys, nil
}

func skipJSONValue(dec *json.Decoder) error {
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	delim, isDelim := tok.(json.Delim)
	if !isDelim {
		return nil
	}
	var closeDelim json.Delim
	switch delim {
	case '{':
		closeDelim = '}'
	case '[':
		closeDelim = ']'
	default:
		return fmt.Errorf("unexpected delimiter %v", delim)
	}
	for dec.More() {
		if delim == '{' {
			if _, err := dec.Token(); err != nil {
				return err
			}
		}
		if err := skipJSONValue(dec); err != nil {
			return err
		}
	}
	endTok, err := dec.Token()
	if err != nil {
		return err
	}
	if endTok == io.EOF || endTok != closeDelim {
		return fmt.Errorf("expected closing %v, got %v", closeDelim, endTok)
	}
	return nil
}

func resolveSchemaRef(prop map[string]any, defs map[string]any) map[string]any {
	ref, _ := prop["$ref"].(string)
	if !strings.HasPrefix(ref, "#/$defs/") || defs == nil {
		return prop
	}
	targetName := strings.TrimPrefix(ref, "#/$defs/")
	target, ok := defs[targetName].(map[string]any)
	if !ok {
		return prop
	}
	merged := make(map[string]any, len(target)+len(prop))
	for k, v := range target {
		merged[k] = v
	}
	for k, v := range prop {
		if k == "$ref" {
			continue
		}
		merged[k] = v
	}
	return merged
}

func collectConditionalRequired(rawAllOf any) map[string][]string {
	condReq := make(map[string][]string)
	rules, ok := rawAllOf.([]any)
	if !ok {
		return condReq
	}
	for _, r := range rules {
		rule, ok := r.(map[string]any)
		if !ok {
			continue
		}
		ifBlock, _ := rule["if"].(map[string]any)
		thenBlock, _ := rule["then"].(map[string]any)
		if ifBlock == nil || thenBlock == nil {
			continue
		}
		ifProps, _ := ifBlock["properties"].(map[string]any)
		if len(ifProps) == 0 {
			continue
		}
		var condParts []string
		var propKeys []string
		for k := range ifProps {
			propKeys = append(propKeys, k)
		}
		sort.Strings(propKeys)
		for _, k := range propKeys {
			condObj, _ := ifProps[k].(map[string]any)
			if condObj != nil {
				if c, hasConst := condObj["const"]; hasConst {
					condParts = append(condParts, fmt.Sprintf("`%s=%v`", k, c))
				}
			}
		}
		if len(condParts) == 0 {
			continue
		}
		condLabel := strings.Join(condParts, " & ")
		for _, reqKey := range toStringSlice(thenBlock["required"]) {
			if !slices.Contains(condReq[reqKey], condLabel) {
				condReq[reqKey] = append(condReq[reqKey], condLabel)
			}
		}
	}
	return condReq
}

func formatSchemaType(prop map[string]any, defs map[string]any) string {
	if c, ok := prop["const"]; ok {
		return "`" + formatJSONScalar(c) + "`"
	}
	if enumVals, ok := prop["enum"].([]any); ok && len(enumVals) > 0 {
		var formatted []string
		for _, v := range enumVals {
			formatted = append(formatted, "`"+formatJSONScalar(v)+"`")
		}
		return strings.Join(formatted, ", ")
	}
	typ, _ := prop["type"].(string)
	switch typ {
	case "array":
		if items, ok := prop["items"].(map[string]any); ok {
			resolvedItems := resolveSchemaRef(items, defs)
			if itemEnum, ok := resolvedItems["enum"].([]any); ok && len(itemEnum) > 0 {
				var vals []string
				for _, v := range itemEnum {
					vals = append(vals, "`"+formatJSONScalar(v)+"`")
				}
				return "array of (" + strings.Join(vals, ", ") + ")"
			}
			if itemType, ok := resolvedItems["type"].(string); ok && itemType != "" {
				return "array of " + itemType
			}
		}
		return "array"
	case "integer":
		if minVal, ok := prop["minimum"].(float64); ok {
			return fmt.Sprintf("integer (>= %d)", int(minVal))
		}
		return "integer"
	case "boolean":
		if defVal, ok := prop["default"].(bool); ok {
			return fmt.Sprintf("boolean (default `%t`)", defVal)
		}
		return "boolean"
	case "string":
		if defVal, ok := prop["default"].(string); ok && defVal != "" {
			return fmt.Sprintf("string (default `%s`)", defVal)
		}
		return "string"
	case "":
		return "any"
	default:
		return typ
	}
}

func formatRequired(key string, reqSet map[string]bool, condReq map[string][]string) string {
	if reqSet[key] {
		return "Yes"
	}
	if conds := condReq[key]; len(conds) > 0 {
		return "If " + strings.Join(conds, ", ")
	}
	return "No"
}

func formatDescription(rawProp, resolved map[string]any) string {
	desc, _ := rawProp["description"].(string)
	if strings.TrimSpace(desc) == "" {
		desc, _ = resolved["description"].(string)
	}
	if pat, ok := resolved["pattern"].(string); ok && pat != "" && pat != "\\S" && !strings.Contains(desc, pat) {
		if desc != "" {
			desc += fmt.Sprintf(" Pattern: `%s`.", pat)
		} else {
			desc = fmt.Sprintf("Pattern: `%s`.", pat)
		}
	}
	if strings.TrimSpace(desc) == "" {
		return "—"
	}
	return strings.TrimSpace(desc)
}

func formatJSONScalar(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		if x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	default:
		return fmt.Sprintf("%v", x)
	}
}

func toStringSlice(raw any) []string {
	arr, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func escapeTableCell(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "|", `\|`)
	return s
}
