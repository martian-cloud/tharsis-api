package audit

import (
	"embed"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/google/jsonschema-go/jsonschema"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// The event catalog for schema version 1: the envelope schema, and the details schemas the actions name. These
// files are the contract verifiers and SIEM parsers rely on, so every change must keep stored events valid: see
// the versioning rules in details.go.
//
//go:embed schema/v1/*.json
var schemaFiles embed.FS

// catalogSchemas holds the resolved schemas of one catalog version.
type catalogSchemas struct {
	envelope *jsonschema.Resolved
	// details holds one resolved schema per $defs entry of details.json, by name.
	details map[string]*jsonschema.Resolved
	// targetTypes are the TRN types the envelope allows a target to have.
	targetTypes []trn.Type
}

// schemas is the catalog that CreateAuditEvent validates every event against. It is loaded at init, so a
// malformed schema fails at startup and in every test rather than on the first write.
var schemas = mustLoadCatalogSchemas()

func mustLoadCatalogSchemas() *catalogSchemas {
	s, err := loadCatalogSchemas()
	if err != nil {
		panic(fmt.Sprintf("failed to load audit event catalog: %v", err))
	}
	return s
}

func loadCatalogSchemas() (*catalogSchemas, error) {
	envelope, err := readSchema("schema/v1/event.json")
	if err != nil {
		return nil, err
	}

	resolvedEnvelope, err := envelope.Resolve(nil)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve event.json: %w", err)
	}

	details, err := readSchema("schema/v1/details.json")
	if err != nil {
		return nil, err
	}

	resolvedDetails := map[string]*jsonschema.Resolved{}
	for name := range details.Defs {
		// Each details schema is the document itself with its root pointing at one definition, so references
		// between definitions (#/$defs/id) resolve within the document.
		root := &jsonschema.Schema{
			Schema: details.Schema,
			ID:     details.ID,
			Defs:   maps.Clone(details.Defs),
			Ref:    "#/$defs/" + name,
		}

		resolved, rErr := root.Resolve(nil)
		if rErr != nil {
			return nil, fmt.Errorf("failed to resolve details schema %q: %w", name, rErr)
		}
		resolvedDetails[name] = resolved
	}

	targetTypeDef, ok := envelope.Defs["target_type"]
	if !ok || len(targetTypeDef.Enum) == 0 {
		return nil, fmt.Errorf("event.json has no target_type enum")
	}
	targetTypes := make([]trn.Type, 0, len(targetTypeDef.Enum))
	for _, value := range targetTypeDef.Enum {
		name, isString := value.(string)
		if !isString {
			return nil, fmt.Errorf("event.json has a target type that isn't a string: %v", value)
		}
		targetTypes = append(targetTypes, trn.Type(name))
	}

	return &catalogSchemas{envelope: resolvedEnvelope, details: resolvedDetails, targetTypes: targetTypes}, nil
}

// TargetTypes returns the TRN types an event's targets can have.
func TargetTypes() []trn.Type {
	return slices.Clone(schemas.targetTypes)
}

func readSchema(path string) (*jsonschema.Schema, error) {
	data, err := schemaFiles.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read %s: %w", path, err)
	}

	var schema jsonschema.Schema
	if err = json.Unmarshal(data, &schema); err != nil {
		return nil, fmt.Errorf("failed to parse %s: %w", path, err)
	}

	return &schema, nil
}

// validate checks an event's canonical bytes against the envelope schema, and its details against the schema
// its details_schema names, as a verifier would.
func (c *catalogSchemas) validate(eventBytes []byte) error {
	var value map[string]any
	if err := json.Unmarshal(eventBytes, &value); err != nil {
		return fmt.Errorf("failed to parse event: %w", err)
	}

	if err := c.envelope.Validate(value); err != nil {
		return fmt.Errorf("event does not match the envelope schema: %w", err)
	}

	// The envelope requires details_schema to be a string.
	detailsSchema, _ := value["details_schema"].(string)

	detailsResolved, ok := c.details[detailsSchema]
	if !ok {
		return fmt.Errorf("unknown details schema %q", detailsSchema)
	}

	if err := detailsResolved.Validate(value["details"]); err != nil {
		return fmt.Errorf("details do not match the %q schema: %w", detailsSchema, err)
	}

	return nil
}
