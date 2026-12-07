package audit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// The details schemas say what an ID names with x-resource (a TRN type, or false for none) or x-resource-from (a
// sibling field holding the type), and mark a field whose change summarizes the event with x-summary.

// DetailValueKind is the type of a recorded details value.
type DetailValueKind string

// DetailValueKind values.
const (
	DetailValueString    DetailValueKind = "string"
	DetailValueBoolean   DetailValueKind = "boolean"
	DetailValueInteger   DetailValueKind = "integer"
	DetailValueTime      DetailValueKind = "time"
	DetailValueEnum      DetailValueKind = "enum"
	DetailValueReference DetailValueKind = "reference"
	DetailValueList      DetailValueKind = "list"
	DetailValueObject    DetailValueKind = "object"
)

// DetailValue is one recorded value. A recorded null is a nil *DetailValue.
type DetailValue struct {
	Kind DetailValueKind
	// Text is a string, an enum value as recorded, a time as recorded, or the recorded ID of a reference.
	Text    string
	Boolean bool
	Integer int64
	Time    time.Time
	// ResourceType is the type of resource a reference names.
	ResourceType trn.Type
	Items        []*DetailValue
	Fields       []DetailField
}

// DetailField is a recorded field by its catalog name.
type DetailField struct {
	Name  string
	Value *DetailValue
}

// DetailChange is a field a previous object holds a value for: Previous is that value, and Current the field's.
type DetailChange struct {
	Name     string
	Previous *DetailValue
	Current  *DetailValue
	// Summary is set for a field the catalog marks as summarizing the event.
	Summary bool
}

// Details are recorded details read by their schema.
type Details struct {
	// Fields are the recorded fields in the schema's order, without previous and changed_fields.
	Fields  []DetailField
	Changes []DetailChange
	// ChangedFields are the catalog names of the fields an update changed without recording their values.
	ChangedFields []string
}

// DescribeDetails reads details recorded with the named schema as typed fields, with each field a previous object
// covers as a change. Details of a schema the catalog doesn't have are read by their JSON types.
func DescribeDetails(schema string, raw json.RawMessage) (*Details, error) {
	described := &Details{Fields: []DetailField{}, Changes: []DetailChange{}, ChangedFields: []string{}}
	if len(bytes.TrimSpace(raw)) == 0 {
		return described, nil
	}

	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, fmt.Errorf("failed to parse details: %w", err)
	}
	recorded, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("details are not an object")
	}

	shape := detailsShapes.defs[schema]
	for _, name := range shape.fieldNames(recorded) {
		if name == "previous" || name == "changed_fields" {
			continue
		}
		described.Fields = append(described.Fields, DetailField{Name: name, Value: shape.property(name).describe(recorded[name], recorded)})
	}

	if previous, isObject := recorded["previous"].(map[string]any); isObject {
		previousShape := shape.property("previous").resolved()
		for _, name := range previousShape.changeNames(previous, recorded) {
			current := shape.property(name)
			described.Changes = append(described.Changes, DetailChange{
				Name:     name,
				Previous: previousShape.property(name).describe(previous[name], previous),
				Current:  current.describe(recorded[name], recorded),
				Summary:  current.isSummary(),
			})
		}
	}

	if fields, isList := recorded["changed_fields"].([]any); isList {
		for _, field := range fields {
			described.ChangedFields = append(described.ChangedFields, fmt.Sprint(field))
		}
	}
	return described, nil
}

// detailsShape is a node of a details schema, as far as describing recorded details needs it: its JSON types and
// the catalog's annotations.
type detailsShape struct {
	types      []string
	format     string
	enum       bool
	ref        string
	items      *detailsShape
	properties []detailsProperty
	additional *detailsShape
	// resource is the TRN type of what an ID names; opaque marks an ID that names no resource.
	resource     string
	opaque       bool
	resourceFrom string
	summary      bool
}

type detailsProperty struct {
	name  string
	shape *detailsShape
}

type detailsDocument struct {
	defs map[string]*detailsShape
}

// detailsShapes is details.json read in its property order, which the order of described fields follows.
var detailsShapes = mustLoadDetailsShapes()

func mustLoadDetailsShapes() *detailsDocument {
	data, err := schemaFiles.ReadFile("schema/v1/details.json")
	if err != nil {
		panic(fmt.Sprintf("failed to read details.json: %v", err))
	}
	document, err := parseDetailsShapes(data)
	if err != nil {
		panic(fmt.Sprintf("failed to read details.json: %v", err))
	}
	return document
}

func parseDetailsShapes(data []byte) (*detailsDocument, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	root, err := decodeOrdered(decoder)
	if err != nil {
		return nil, err
	}
	object, ok := root.(orderedObject)
	if !ok {
		return nil, fmt.Errorf("details.json is not an object")
	}
	defs, _ := object.get("$defs").(orderedObject)

	document := &detailsDocument{defs: map[string]*detailsShape{}}
	for _, member := range defs {
		document.defs[member.key] = document.shapeOf(member.value)
	}
	return document, nil
}

func (d *detailsDocument) shapeOf(value any) *detailsShape {
	object, ok := value.(orderedObject)
	if !ok {
		return &detailsShape{}
	}
	shape := &detailsShape{}
	switch types := object.get("type").(type) {
	case string:
		shape.types = []string{types}
	case []any:
		for _, t := range types {
			shape.types = append(shape.types, fmt.Sprint(t))
		}
	}
	shape.format, _ = object.get("format").(string)
	_, shape.enum = object.get("enum").([]any)
	shape.ref, _ = object.get("$ref").(string)
	if items := object.get("items"); items != nil {
		shape.items = d.shapeOf(items)
	}
	if properties, isObject := object.get("properties").(orderedObject); isObject {
		for _, member := range properties {
			shape.properties = append(shape.properties, detailsProperty{name: member.key, shape: d.shapeOf(member.value)})
		}
	}
	if additional, isObject := object.get("additionalProperties").(orderedObject); isObject {
		shape.additional = d.shapeOf(additional)
	}
	switch resource := object.get("x-resource").(type) {
	case string:
		shape.resource = resource
	case bool:
		shape.opaque = !resource
	}
	shape.resourceFrom, _ = object.get("x-resource-from").(string)
	shape.summary, _ = object.get("x-summary").(bool)
	return shape
}

// resolved follows a shape's $ref, keeping the annotations of the shape that refers, which say what the referred
// shape means in that place.
func (s *detailsShape) resolved() *detailsShape {
	for depth := 0; s != nil && s.ref != "" && depth < 8; depth++ {
		target := detailsShapes.lookup(s.ref)
		if target == nil {
			return &detailsShape{}
		}
		merged := *target
		if s.resource != "" || s.opaque {
			merged.resource, merged.opaque = s.resource, s.opaque
		}
		if s.resourceFrom != "" {
			merged.resourceFrom = s.resourceFrom
		}
		merged.summary = merged.summary || s.summary
		s = &merged
	}
	return s
}

// lookup returns the shape a $ref such as #/$defs/service_account/properties/oidc_trust_policy_issuers points to.
func (d *detailsDocument) lookup(ref string) *detailsShape {
	segments := strings.Split(strings.TrimPrefix(ref, "#/$defs/"), "/")
	shape := d.defs[segments[0]]
	for i := 1; shape != nil && i < len(segments); i++ {
		switch segments[i] {
		case "properties":
			if i+1 >= len(segments) {
				return nil
			}
			shape = shape.resolved().property(segments[i+1])
			i++
		case "items":
			shape = shape.resolved().items
		default:
			return nil
		}
	}
	return shape
}

// isSummary reports whether the catalog marks the shape's field as summarizing the event.
func (s *detailsShape) isSummary() bool {
	resolved := s.resolved()
	return resolved != nil && resolved.summary
}

// property returns the shape of a property, or nil when the schema doesn't have it.
func (s *detailsShape) property(name string) *detailsShape {
	s = s.resolved()
	if s == nil {
		return nil
	}
	for _, property := range s.properties {
		if property.name == name {
			return property.shape
		}
	}
	return s.additional
}

// fieldNames returns the names of an object's recorded fields: those the schema has in its order, then the rest
// sorted.
func (s *detailsShape) fieldNames(recorded map[string]any) []string {
	names := []string{}
	known := map[string]bool{}
	if resolved := s.resolved(); resolved != nil {
		for _, property := range resolved.properties {
			known[property.name] = true
			if _, ok := recorded[property.name]; ok {
				names = append(names, property.name)
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(recorded)) {
		if !known[name] {
			names = append(names, name)
		}
	}
	return names
}

// changeNames returns the fields a previous object covers: those its schema defines that are recorded before or
// after, so a field with no previous value, such as the parent of a group that was a root, is still a change, then
// any others it holds.
func (s *detailsShape) changeNames(previous, recorded map[string]any) []string {
	names := []string{}
	known := map[string]bool{}
	if resolved := s.resolved(); resolved != nil {
		for _, property := range resolved.properties {
			known[property.name] = true
			_, before := previous[property.name]
			_, after := recorded[property.name]
			if before || after {
				names = append(names, property.name)
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(previous)) {
		if !known[name] {
			names = append(names, name)
		}
	}
	return names
}

// describe reads one recorded value by its shape, which is nil for a value the schema doesn't describe. parent is
// the object the value is in, which a resource type from a sibling field is read from.
func (s *detailsShape) describe(value any, parent map[string]any) *DetailValue {
	s = s.resolved()
	if s == nil {
		s = &detailsShape{}
	}

	resourceType := s.resource
	if s.resourceFrom != "" {
		resourceType, _ = parent[s.resourceFrom].(string)
	}
	if s.opaque {
		resourceType = ""
	}

	switch v := value.(type) {
	case nil:
		return nil
	case bool:
		return &DetailValue{Kind: DetailValueBoolean, Boolean: v}
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return &DetailValue{Kind: DetailValueInteger, Integer: n}
		}
		return &DetailValue{Kind: DetailValueString, Text: v.String()}
	case string:
		switch {
		case resourceType != "":
			return &DetailValue{Kind: DetailValueReference, Text: v, ResourceType: trn.Type(resourceType)}
		case s.format == "date-time":
			if parsed, err := time.Parse(time.RFC3339Nano, v); err == nil {
				return &DetailValue{Kind: DetailValueTime, Text: v, Time: parsed}
			}
		case s.enum:
			return &DetailValue{Kind: DetailValueEnum, Text: v}
		}
		return &DetailValue{Kind: DetailValueString, Text: v}
	case []any:
		items := s.items.resolved()
		if resourceType != "" {
			// A list of IDs names resources of the type its property says.
			copied := detailsShape{}
			if items != nil {
				copied = *items
			}
			copied.resource, copied.opaque = resourceType, false
			items = &copied
		}
		list := &DetailValue{Kind: DetailValueList, Items: []*DetailValue{}}
		for _, item := range v {
			list.Items = append(list.Items, items.describe(item, parent))
		}
		return list
	case map[string]any:
		object := &DetailValue{Kind: DetailValueObject, Fields: []DetailField{}}
		for _, name := range s.fieldNames(v) {
			object.Fields = append(object.Fields, DetailField{Name: name, Value: s.property(name).describe(v[name], v)})
		}
		return object
	default:
		return &DetailValue{Kind: DetailValueString, Text: fmt.Sprint(v)}
	}
}

// orderedObject is a JSON object that keeps its members' order, which encoding/json maps don't.
type orderedObject []orderedMember

type orderedMember struct {
	key   string
	value any
}

func (o orderedObject) get(key string) any {
	for _, member := range o {
		if member.key == key {
			return member.value
		}
	}
	return nil
}

// decodeOrdered decodes the next JSON value, with objects as orderedObject.
func decodeOrdered(decoder *json.Decoder) (any, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return token, nil
	}
	switch delim {
	case '{':
		object := orderedObject{}
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return nil, err
			}
			key, _ := keyToken.(string)
			value, err := decodeOrdered(decoder)
			if err != nil {
				return nil, err
			}
			object = append(object, orderedMember{key: key, value: value})
		}
		_, err = decoder.Token()
		return object, err
	case '[':
		list := []any{}
		for decoder.More() {
			value, err := decodeOrdered(decoder)
			if err != nil {
				return nil, err
			}
			list = append(list, value)
		}
		_, err = decoder.Token()
		return list, err
	default:
		return nil, fmt.Errorf("unexpected %v", delim)
	}
}
