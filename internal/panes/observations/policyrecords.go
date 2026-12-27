package observations

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	pb "github.com/omniviewdev/systems-broker/api/policy/v1alpha1"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	maxPolicyColumns  = 6
	policyColumnWidth = 10
	noPolicyProbe     = "Choose a record type in Policies, then Tab here"
	unloadedProbe     = "This record type left the session: its policy was unloaded. Load it again in Policies"
	sensitiveOmitted  = "omitted (sensitive)"
)

// policyColumn is one shown field of a policy record type.
type policyColumn struct {
	field protoreflect.FieldDescriptor
	spec  *pb.Field
	label string
}

// policyView describes the watched record type: its policy, its local document and its columns.
type policyView struct {
	loaded  *client.LoadedPolicy
	record  *pb.RecordType
	columns []policyColumn
	fields  []policyColumn
}

// loadedFor returns the loaded policy that registered probe.
func (state *policyState) loadedFor(probe string) *client.LoadedPolicy {
	for _, loaded := range state.loaded {
		for _, capability := range loaded.Probes {
			if capability.GetDescriptor_().GetId() == probe {
				return loaded
			}
		}
	}
	return nil
}

// policyRecordView builds the columns of the watched record type from the schema the broker returned,
// with labels, units and column order from the local document when this console loaded it.
func (model *Model) policyRecordView() *policyView {
	probe := model.policies.probe
	loaded := model.policies.loadedFor(probe)
	if loaded == nil {
		return nil
	}
	empty, err := loaded.Decode(probe, &v1.Record{})
	if err != nil {
		return nil
	}
	view := &policyView{loaded: loaded}
	if local := model.policies.local[loaded.Handle]; local != nil {
		name := recordTypeName(string(empty.Descriptor().FullName()))
		for _, record := range local.document.GetSpec().GetRecords() {
			if record.GetType() == name {
				view.record = record
			}
		}
	}
	descriptors := empty.Descriptor().Fields()
	for index := range descriptors.Len() {
		field := descriptors.Get(index)
		column := policyColumn{field: field, label: string(field.Name())}
		for _, spec := range view.record.GetFields() {
			if spec.GetName() == string(field.Name()) {
				column.spec = spec
				if label := spec.GetDisplay().GetLabel(); label != "" {
					column.label = label
				}
			}
		}
		view.fields = append(view.fields, column)
	}
	view.columns = shownColumns(view.fields)
	return view
}

// shownColumns orders columns by the document's display.column, then by field number, without hidden ones.
func shownColumns(fields []policyColumn) []policyColumn {
	shown := make([]policyColumn, 0, len(fields))
	for _, column := range fields {
		if !column.spec.GetDisplay().GetHidden() {
			shown = append(shown, column)
		}
	}
	slices.SortStableFunc(shown, func(left, right policyColumn) int {
		leftOrder, rightOrder := left.spec.GetDisplay().GetColumn(), right.spec.GetDisplay().GetColumn()
		switch {
		case leftOrder != 0 && rightOrder != 0:
			return cmp.Compare(leftOrder, rightOrder)
		case leftOrder != 0:
			return -1
		case rightOrder != 0:
			return 1
		}
		return cmp.Compare(left.field.Number(), right.field.Number())
	})
	return shown[:min(len(shown), maxPolicyColumns)]
}

func (view *policyView) tableColumns() []ui.Column {
	columns := make([]ui.Column, 0, len(view.columns))
	for _, column := range view.columns {
		columns = append(columns, ui.Column{Title: ui.Safe(column.label), Width: 0, Min: policyColumnWidth})
	}
	return columns
}

// policyValue formats one field of a decoded record. An absent field is never a zero.
func policyValue(message protoreflect.Message, column *policyColumn) string {
	if message == nil || !message.Has(column.field) {
		if column.spec.GetSensitive() {
			return sensitiveOmitted
		}
		return unreportedText
	}
	value := message.Get(column.field)
	field := column.field
	unit := column.spec.GetUnit()
	switch field.Kind() {
	case protoreflect.StringKind:
		return ui.Safe(value.String())
	case protoreflect.BoolKind:
		if value.Bool() {
			return "yes"
		}
		return "no"
	case protoreflect.EnumKind:
		return enumText(field, value.Enum())
	case protoreflect.Uint64Kind:
		return unsignedText(value.Uint(), unit)
	case protoreflect.Int64Kind:
		return signedText(value.Int(), unit, column.spec.GetType())
	case protoreflect.DoubleKind:
		return doubleText(value.Float(), unit)
	case protoreflect.MessageKind:
		return messageText(value.Message())
	case protoreflect.BytesKind, protoreflect.FloatKind, protoreflect.Int32Kind, protoreflect.Sint32Kind,
		protoreflect.Uint32Kind, protoreflect.Sint64Kind, protoreflect.Sfixed32Kind, protoreflect.Fixed32Kind,
		protoreflect.Sfixed64Kind, protoreflect.Fixed64Kind, protoreflect.GroupKind:
	}
	return unknownText
}

func enumText(field protoreflect.FieldDescriptor, number protoreflect.EnumNumber) string {
	value := field.Enum().Values().ByNumber(number)
	if value == nil || number == 0 {
		return "unknown (" + strconv.Itoa(int(number)) + ")"
	}
	prefix := strings.ToUpper(string(field.Name())) + "_"
	return strings.ToLower(strings.TrimPrefix(string(value.Name()), prefix))
}

func unsignedText(value uint64, unit pb.Unit) string {
	switch unit {
	case pb.Unit_UNIT_BYTES:
		return ui.Bytes(value)
	case pb.Unit_UNIT_BYTES_PER_SECOND:
		return ui.Bytes(value) + perSecond
	case pb.Unit_UNIT_NS:
		return durationText(value)
	case pb.Unit_UNIT_SECONDS:
		return strconv.FormatUint(value, 10) + " s"
	case pb.Unit_UNIT_PERCENT:
		return strconv.FormatUint(value, 10) + "%"
	case pb.Unit_UNIT_UNIX_NS:
		if value > math.MaxInt64 {
			return invalidNativeText
		}
		return wallTime(int64(value))
	case pb.Unit_UNIT_UNSPECIFIED, pb.Unit_UNIT_COUNT, pb.Unit_UNIT_RATIO:
	}
	return strconv.FormatUint(value, 10)
}

func signedText(value int64, unit pb.Unit, kind pb.FieldType) string {
	switch {
	case kind == pb.FieldType_FIELD_TYPE_TIMESTAMP || unit == pb.Unit_UNIT_UNIX_NS:
		return wallTime(value)
	case kind == pb.FieldType_FIELD_TYPE_DURATION || unit == pb.Unit_UNIT_NS:
		return signedDuration(value)
	case unit == pb.Unit_UNIT_SECONDS:
		return strconv.FormatInt(value, 10) + " s"
	case unit == pb.Unit_UNIT_PERCENT:
		return strconv.FormatInt(value, 10) + "%"
	case value >= 0 && (unit == pb.Unit_UNIT_BYTES || unit == pb.Unit_UNIT_BYTES_PER_SECOND):
		return unsignedText(uint64(value), unit)
	}
	return strconv.FormatInt(value, 10)
}

func doubleText(value float64, unit pb.Unit) string {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return invalidNativeText
	}
	switch unit {
	case pb.Unit_UNIT_PERCENT:
		return percent(value)
	case pb.Unit_UNIT_RATIO:
		return percent(value * percentScale)
	case pb.Unit_UNIT_SECONDS:
		return strconv.FormatFloat(value, 'f', -1, 64) + " s"
	case pb.Unit_UNIT_BYTES_PER_SECOND:
		if value >= 0 && value < math.MaxUint64 {
			return ui.Bytes(uint64(value)) + perSecond
		}
	case pb.Unit_UNIT_UNSPECIFIED, pb.Unit_UNIT_COUNT, pb.Unit_UNIT_BYTES, pb.Unit_UNIT_NS, pb.Unit_UNIT_UNIX_NS:
	}
	return strconv.FormatFloat(value, 'g', -1, 64)
}

// messageText formats the one message field type a policy has: a broker.v1.ProcessRef.
func messageText(message protoreflect.Message) string {
	if pid := message.Descriptor().Fields().ByName("pid"); pid != nil && message.Has(pid) {
		return "pid " + strconv.FormatUint(message.Get(pid).Uint(), 10)
	}
	return unknownText
}

// startPolicyView lists the loaded policies for Policies, and explains an empty Policy records view.
// Policy records otherwise start as any watched view does.
func (model *Model) startPolicyView(mode rowMode, dispose tea.Cmd) (tea.Cmd, bool) {
	switch {
	case mode == policyRows:
		return model.startPolicies(dispose), true
	case mode == policyRecordRows && model.policies.probe == "":
		model.rows, model.metadata, model.loading, model.policyView = observationRows{model: model}, nil, false, nil
		model.table.Sync(&model.rows)
		model.status = noPolicyProbe
		return dispose, true
	}
	return nil, false
}

// rebuildPolicyView lays out Policies, or the watched records of a policy record type.
func (model *Model) rebuildPolicyView(records []*v1.Record) {
	if model.current().mode == policyRows {
		model.rebuildPolicies()
		return
	}
	model.rows = observationRows{model: model, items: model.rebuildPolicyRecords(records), context: model.metadata}
	model.filter()
}

// rebuildPolicyRecords decodes the watched records once per committed change; cells only format.
func (model *Model) rebuildPolicyRecords(records []*v1.Record) []observationRow {
	view, previous := model.policyRecordView(), model.policyView
	model.policyView = view
	if view == nil {
		return nil
	}
	if previous == nil || !sameColumns(previous.columns, view.columns) {
		model.table = ui.NewTable(view.tableColumns()...)
		model.Resize(model.width, model.height)
	}
	items := make([]observationRow, 0, len(records))
	undecoded := 0
	for _, record := range records {
		if len(record.GetPayload()) == 0 && record.GetValue() == nil {
			continue
		}
		message, err := view.loaded.Decode(model.policies.probe, record)
		if err != nil {
			undecoded++
			continue
		}
		items = append(items, observationRow{
			key:  rowKey{probe: model.policies.probe, resource: record.GetId()},
			mode: policyRecordRows, record: record, message: message,
		})
	}
	if undecoded != 0 {
		model.status += " · " + strconv.Itoa(undecoded) + " records did not match the schema and are not shown"
	}
	return items
}

func sameColumns(left, right []policyColumn) bool {
	return slices.EqualFunc(left, right, func(one, other policyColumn) bool {
		return one.label == other.label && one.field.FullName() == other.field.FullName()
	})
}

func (rows *observationRows) policyRecordCells(row *observationRow, cells []string) {
	view := rows.model.policyView
	if view == nil {
		return
	}
	for index := range view.columns {
		if index < len(cells) {
			cells[index] = policyValue(row.message, &view.columns[index])
		}
	}
}

func (model *Model) policyRecordDetails(text *detailText, row *observationRow) {
	view := model.policyView
	if view == nil {
		return
	}
	for index := range view.fields {
		column := &view.fields[index]
		value := policyValue(row.message, column)
		note := fieldNote(column.spec)
		if note != "" && value != unreportedText && value != sensitiveOmitted {
			value += " · " + note
		}
		if value == sensitiveOmitted {
			text.addTone(column.label, value+": the grant lacks read_sensitive", detailWarning)
		} else {
			text.measurement(column.label, value)
		}
		if text.clipped {
			break
		}
	}
	if !text.diagnostics() {
		return
	}
	text.add("Record ID", row.record.GetId())
	text.add("Record type", string(row.message.Descriptor().FullName()))
	if view.record == nil {
		text.add("Units", "not known here: the policy was not loaded by this console, so only names are shown")
	}
}

// fieldNote names how a value evolves and its unit, from the local document.
func fieldNote(spec *pb.Field) string {
	var parts []string
	if kind := spec.GetKind(); kind != pb.FieldKind_FIELD_KIND_UNSPECIFIED {
		parts = append(parts, strings.ToLower(strings.TrimPrefix(kind.String(), "FIELD_KIND_")))
	}
	if unit := spec.GetUnit(); unit != pb.Unit_UNIT_UNSPECIFIED {
		parts = append(parts, strings.ToLower(strings.TrimPrefix(unit.String(), "UNIT_")))
	}
	return strings.Join(parts, ", ")
}

// policyRecordHeader is the two-line header over a record type: what it is, and its limitations.
func (model *Model) policyRecordHeader(width int) string {
	view := model.policyView
	first := ui.DescriptionWarning(model.theme, "Records", noPolicyProbe)
	if view != nil {
		description := view.record.GetDescription()
		if description == "" {
			description = model.policies.probe
		}
		first = ui.Description(model.theme, "Records", ui.Safe(description)+" · live · "+sessionOnlyText)
	}
	limitations := model.metadata.GetMetadata().GetLimitations()
	second := ui.Description(model.theme, "Limits", "none in the last collection")
	switch {
	case model.metadata == nil:
		second = ui.Description(model.theme, "Limits", "not collected yet")
	case len(limitations) != 0:
		second = ui.DescriptionWarning(model.theme, "Limits", ui.Safe(limitationCodes(limitations))+
			" · Enter then d lists them")
	}
	return ui.Clip(first, width) + "\n" + ui.Clip(second, width)
}

// policyRecordsEmpty says why a watched record type has no records; the header is not drawn then.
func (model *Model) policyRecordsEmpty() string {
	limitations := model.metadata.GetMetadata().GetLimitations()
	if len(limitations) == 0 {
		return "No records in the last collection and no limitations: the source has none of these records"
	}
	return "No records in the last collection · limitations: " + ui.Safe(limitationCodes(limitations)) +
		" · Enter then d lists them"
}

// notePolicyLimitations keeps the limitations of the watched record type for the Policies list.
func (model *Model) notePolicyLimitations(batch *v1.Batch) {
	if model.policies.limitations == nil {
		model.policies.limitations = make(map[string][]string)
	}
	model.policies.limitations[model.policies.probe] = batch.GetMetadata().GetLimitations()
}

func (row *observationRow) matchesPolicyRecord(query string, view *policyView) bool {
	if contains(query, row.record.GetId()) {
		return true
	}
	for index := range view.columns {
		if contains(query, policyValue(row.message, &view.columns[index])) {
			return true
		}
	}
	return false
}
