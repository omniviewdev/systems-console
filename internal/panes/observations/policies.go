package observations

import (
	"context"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	pb "github.com/omniviewdev/systems-broker/api/policy/v1alpha1"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"
	"github.com/omniviewdev/systems-broker/pkg/policy"
	"github.com/omniviewdev/systems-broker/pkg/policy/yamlload"

	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	probeCollectionPolicy = "collection.policy"
	policyCallTimeout     = 15 * time.Second
	maxPolicyPathBytes    = 4096
	maxPolicyProblems     = 64
	policyNameWidth       = 28
	policyKindWidth       = 8
	policyStateWidth      = 14
	policyNotGranted      = "collection_grants (--collection-grants FILE); policies only validate"
	policyUnsupported     = "Not supported by this broker: collection policies need a newer broker"
	sessionOnlyText       = "a loaded policy lives only in this session and ends when you disconnect"
	sensitiveClass        = "read_sensitive"
	kindError             = "error"
	kindWarning           = "warning"
)

// policyAction is what a typed policy path is for.
type policyAction uint8

const (
	policyValidate policyAction = iota + 1
	policyLoad
)

// policyProblem is one located diagnostic of the last validation or load. Text is the whole
// file:line:column: pointer: message line; place is the file's base name with line and column.
type policyProblem struct {
	text    string
	place   string
	message string
	code    string
	warning bool
}

// localPolicy is the document this console loaded under a handle: it supplies units and labels that the
// broker's schema does not carry, and the file the policy came from.
type localPolicy struct {
	document *pb.CollectionPolicy
	file     string
	// warnings are the load's warnings at their lines; the broker's list does not repeat them.
	warnings []policyProblem
}

// policyState holds the collection policies of the session. The broker owns the loaded policies; the
// console keeps the documents it loaded, the problems of its last action, and the limitations it saw.
type policyState struct {
	local       map[string]*localPolicy
	limitations map[string][]string
	report      string
	failure     string
	probe       string
	draft       string
	confirm     string
	loaded      []*client.LoadedPolicy
	problems    []policyProblem
	action      policyAction
	editing     bool
	listed      bool
}

type policiesMsg struct {
	err    error
	loaded []*client.LoadedPolicy
	stamp  messageStamp
}

type policyActionMsg struct {
	err      error
	loaded   *client.LoadedPolicy
	document *pb.CollectionPolicy
	file     string
	unload   string
	problems []policyProblem
	stamp    messageStamp
	action   policyAction
}

func (model *Model) policyGrants() *pb.CollectionGrants {
	if model.session == nil {
		return nil
	}
	return model.session.CollectionGrants()
}

// startPolicies lists the policies the broker holds for this session. It reads no source.
func (model *Model) startPolicies(dispose tea.Cmd) tea.Cmd {
	// Nothing here is a watched collection: no age, no envelope.
	model.metadata = nil
	model.rebuildPolicies()
	if model.session == nil {
		return dispose
	}
	model.loading = !model.policies.listed
	model.status = "Listing loaded collection policies"
	broker, stamp, ctx := model.session.Client(), model.stamp(), model.session.Context()
	list := func() tea.Msg {
		timed, cancel := context.WithTimeout(ctx, policyCallTimeout)
		defer cancel()
		loaded, err := broker.ListPolicies(timed)
		return policiesMsg{stamp: stamp, loaded: loaded, err: err}
	}
	return tea.Batch(dispose, list)
}

func (model *Model) acceptPolicies(message *policiesMsg) {
	if !model.accepts(message.stamp) {
		return
	}
	model.loading = false
	model.policies.listed = true
	if message.err != nil {
		model.policies.failure = policyFailure(message.err)
		model.status = model.policies.failure
		model.rebuildPolicies()
		return
	}
	model.policies.failure = ""
	model.policies.loaded = message.loaded
	model.status = strconv.Itoa(len(message.loaded)) + " policies loaded in this session"
	model.rebuildPolicies()
}

func policyFailure(err error) string {
	if status, ok := errors.AsType[*client.Error](err); ok && status.Code == v1.Code_UNSUPPORTED {
		return policyUnsupported
	}
	return "Unavailable: " + operationError(err)
}

// rebuildPolicies lays out the Policies rows: problems of the last action, the grant, then one row per
// record type of each loaded policy.
func (model *Model) rebuildPolicies() {
	if model.current().mode != policyRows {
		return
	}
	state := &model.policies
	items := make([]observationRow, 0, len(state.problems)+len(state.loaded)*2)
	for index := range state.problems {
		items = append(items, observationRow{
			key:  rowKey{probe: probeCollectionPolicy, resource: "problem", child: strconv.Itoa(index)},
			mode: policyRows, problem: &state.problems[index],
		})
	}
	for index, grant := range model.policyGrants().GetSources() {
		items = append(items, observationRow{
			key:  rowKey{probe: probeCollectionPolicy, resource: "grant", child: strconv.Itoa(index)},
			mode: policyRows, grant: grant,
		})
	}
	for _, loaded := range state.loaded {
		for _, capability := range loaded.Probes {
			id := capability.GetDescriptor_().GetId()
			items = append(items, observationRow{
				key:    rowKey{probe: probeCollectionPolicy, resource: loaded.Handle, child: id},
				mode:   policyRows,
				record: &v1.Record{Id: id, Value: &v1.Record_Capability{Capability: capability}},
				loaded: loaded,
			})
		}
	}
	model.rows = observationRows{model: model, items: items, context: model.metadata}
	model.filter()
}

func sourceKind(kind pb.SourceKind) string {
	switch kind {
	case pb.SourceKind_SOURCE_KIND_CEPH_ADMIN_SOCKET:
		return "Ceph admin socket"
	case pb.SourceKind_SOURCE_KIND_FILE:
		return "file"
	case pb.SourceKind_SOURCE_KIND_UNSPECIFIED:
	}
	return unknownText
}

func dataClass(class pb.DataClass) string {
	return strings.ToLower(strings.TrimPrefix(class.String(), "DATA_CLASS_"))
}

func grantSensitive(grant *pb.SourceGrant) bool {
	return slices.Contains(grant.GetDataClasses(), pb.DataClass_DATA_CLASS_READ_SENSITIVE)
}

func grantClasses(grant *pb.SourceGrant) string {
	classes := make([]string, 0, len(grant.GetDataClasses()))
	for _, class := range grant.GetDataClasses() {
		classes = append(classes, dataClass(class))
	}
	return strings.Join(classes, ", ")
}

func policyColumns(mode rowMode) []ui.Column {
	if mode == policyRecordRows {
		// The record type's own columns replace this once its schema is known.
		return []ui.Column{{Title: "Record", Width: 0}}
	}
	return []ui.Column{
		{Title: kindTitle, Width: policyKindWidth},
		{Title: "Policy / source", Width: 0, Min: policyNameWidth, Middle: true},
		{Title: stateLabel, Width: policyStateWidth},
		{Title: detailColumn, Width: 0},
	}
}

func (rows *observationRows) policyCells(row *observationRow, cells []string) {
	switch {
	case row.problem != nil:
		cells[0], cells[1], cells[2], cells[3] = kindError, row.problem.place, row.problem.code, row.problem.message
		if row.problem.warning {
			cells[0] = kindWarning
		}
	case row.grant != nil:
		cells[0], cells[1] = "grant", sourceKind(row.grant.GetKind())
		cells[2] = "not sensitive"
		if grantSensitive(row.grant) {
			cells[2] = "sensitive"
		}
		cells[3] = strings.Join(row.grant.GetPathGlobs(), ", ") + " · owners " +
			strings.Join(row.grant.GetOwners(), ", ")
	default:
		descriptor := row.record.GetCapability().GetDescriptor_()
		ref := descriptor.GetPolicy()
		cells[0] = "records"
		cells[1] = ref.GetName() + " " + ref.GetVersion() + " · " + recordTypeName(descriptor.GetRecordType())
		cells[2] = capabilityShort(row.record.GetCapability().GetStatus())
		cells[3] = rows.model.policyNotes(row)
	}
}

// recordTypeName is the last part of a fully qualified record message name.
func recordTypeName(fullName string) string {
	return fullName[strings.LastIndexByte(fullName, '.')+1:]
}

func capabilityShort(status v1.CapabilityStatus) string {
	return strings.ToLower(strings.TrimPrefix(strings.TrimPrefix(status.String(), "CAP_"), "CAPABILITY_STATUS_"))
}

// policyNotes summarizes the warnings of a policy and the limitations last seen for a record type.
func (model *Model) policyNotes(row *observationRow) string {
	var notes []string
	if count := len(model.policyWarnings(row.loaded)); count != 0 {
		notes = append(notes, "warnings: "+strconv.Itoa(count))
	}
	limitations, seen := model.policies.limitations[row.record.GetId()]
	switch {
	case !seen:
		notes = append(notes, "not collected yet: Tab shows its records")
	case len(limitations) == 0:
		notes = append(notes, "no limitations in the last collection")
	default:
		notes = append(notes, limitationCodes(limitations))
	}
	return strings.Join(notes, " · ")
}

// limitationCodes lists the distinct codes of policy limitation texts, such as "command_budget".
func limitationCodes(limitations []string) string {
	seen := make(map[string]bool, len(limitations))
	codes := make([]string, 0, len(limitations))
	for _, limitation := range limitations {
		code, _, _ := strings.Cut(strings.TrimPrefix(limitation, "policy: "), " ")
		if !seen[code] {
			seen[code] = true
			codes = append(codes, code)
		}
	}
	return strings.Join(codes, ", ")
}

func (model *Model) policyDetails(text *detailText, row *observationRow) {
	switch {
	case row.message != nil:
		model.policyRecordDetails(text, row)
	case row.problem != nil:
		tone := detailDanger
		if row.problem.warning {
			tone = detailWarning
		}
		text.addTone("Problem", row.problem.message, tone)
		text.add("Where", row.problem.text)
		text.add("Code", row.problem.code)
	case row.grant != nil:
		grantDetails(text, row.grant)
	default:
		model.recordTypeDetails(text, row)
	}
}

func grantDetails(text *detailText, grant *pb.SourceGrant) {
	text.add("Source", sourceKind(grant.GetKind()))
	for _, glob := range grant.GetPathGlobs() {
		text.add("Path", glob)
	}
	text.add("Owners", strings.Join(grant.GetOwners(), ", "))
	text.add("Classes", grantClasses(grant))
	if grantSensitive(grant) {
		text.addTone(
			"Sensitive",
			"granted: requests that reveal object names or configuration values run",
			detailWarning,
		)
	} else {
		text.add("Sensitive", "not granted: sensitive requests are not sent and sensitive fields are omitted")
	}
	interval := "the policy's own"
	if grant.GetMinInterval() != nil {
		interval = grant.GetMinInterval().AsDuration().String()
	}
	text.add("Min interval", interval)
	text.add("Authority", "Fixed when the broker started; the console never writes or widens a grant.")
}

// policyWarnings returns the load warnings of a policy: at their lines when this console loaded it,
// else as the broker lists them.
func (model *Model) policyWarnings(loaded *client.LoadedPolicy) []string {
	if local := model.policies.local[loaded.Handle]; local != nil {
		warnings := make([]string, 0, len(local.warnings))
		for index := range local.warnings {
			warnings = append(warnings, local.warnings[index].text)
		}
		return warnings
	}
	warnings := make([]string, 0, len(loaded.Warnings))
	for _, warning := range loaded.Warnings {
		warnings = append(warnings, yamlload.Printable(warning.GetPointer()+": "+warning.GetMessage()))
	}
	return warnings
}

func (model *Model) recordTypeDetails(text *detailText, row *observationRow) {
	capability := row.record.GetCapability()
	descriptor := capability.GetDescriptor_()
	ref := descriptor.GetPolicy()
	text.add("Policy", ref.GetName()+" "+ref.GetVersion())
	text.add("Records", recordTypeName(descriptor.GetRecordType()))
	text.add("Probe", descriptor.GetId())
	capabilityStatus(text, capability)
	text.add("Reason", capability.GetReason())
	if local := model.policies.local[row.loaded.Handle]; local != nil {
		text.add("File", local.file)
	}
	text.add("Lifetime", sessionOnlyText)
	for _, warning := range model.policyWarnings(row.loaded) {
		text.addTone("Warning", warning, detailWarning)
		if text.clipped {
			break
		}
	}
	limitations, seen := model.policies.limitations[descriptor.GetId()]
	if !seen {
		text.measurement("Limitations", "not collected yet: Tab shows its records")
	}
	if seen && len(limitations) == 0 {
		text.add("Limitations", "none in the last collection")
	}
	for _, limitation := range limitations {
		text.addTone("Limitation", limitationMeaning(limitation), detailWarning)
		if text.clipped {
			break
		}
	}
	if !text.diagnostics() {
		return
	}
	text.add("Handle", ref.GetHandle())
	text.add("Digest", hex.EncodeToString(ref.GetDigest()))
	text.add("Message", descriptor.GetRecordType())
}

// limitationMeaning adds the reader's meaning to the limitations that need it.
func limitationMeaning(limitation string) string {
	switch {
	case strings.Contains(limitation, "command_budget"):
		return limitation + " (the socket's 30 commands per minute are used up in this session; " +
			"the daemon is not busy)"
	case strings.Contains(limitation, "sensitive_omitted"):
		return limitation + " (the grant lacks read_sensitive)"
	}
	return limitation
}

// policyHeader is the two-line header over Policies: lifetime and keys, and what the grant permits.
func (model *Model) policyHeader(width int) string {
	state := &model.policies
	first := ui.Description(model.theme, "Session", sessionOnlyText+" · v validates · l loads · u unloads")
	switch {
	case state.editing:
		verb := "Validate"
		if state.action == policyLoad {
			verb = "Load"
		}
		first = ui.Description(model.theme, verb+" ›", ui.Safe(state.draft)+"▏")
	case state.confirm != "":
		first = ui.DescriptionWarning(model.theme, "Unload", ui.Safe(model.policyName(state.confirm))+
			"? Its record views end at once. y unloads · any other key keeps it")
	case state.report != "":
		first = ui.Description(model.theme, "Result", ui.Safe(state.report))
	}
	grants := model.policyGrants().GetSources()
	second := ui.DescriptionWarning(model.theme, "Grant", "Not granted: "+policyNotGranted)
	if len(grants) != 0 {
		sensitive := "no sensitive data"
		for _, grant := range grants {
			if grantSensitive(grant) {
				sensitive = "sensitive data granted"
			}
		}
		second = ui.Description(model.theme, "Grant", strconv.Itoa(len(grants))+" sources · "+sensitive+
			" · fixed at launch")
	}
	return ui.Clip(first, width) + "\n" + ui.Clip(second, width)
}

func (model *Model) policyName(handle string) string {
	for _, loaded := range model.policies.loaded {
		if loaded.Handle == handle && len(loaded.Probes) != 0 {
			return loaded.Probes[0].GetDescriptor_().GetPolicy().GetName()
		}
	}
	return handle
}

// policyKey takes a key for an open policy prompt or confirmation, and the Policies keys v, l and u. It
// reports whether it used the key.
func (model *Model) policyKey(event tea.KeyPressMsg) (tea.Cmd, bool) {
	state := &model.policies
	if state.editing || state.confirm != "" {
		return model.policyInput(event), true
	}
	if model.current().mode != policyRows {
		return nil, false
	}
	switch event.String() {
	case "v", "l":
		state.editing, state.draft, state.action = true, "", policyValidate
		if event.String() == "l" {
			state.action = policyLoad
		}
		return nil, true
	case "u":
		if row := model.selected(); row != nil && row.loaded != nil {
			state.confirm = row.loaded.Handle
		}
		return nil, true
	}
	return nil, false
}

// policyInput edits the path prompt or answers the unload confirmation.
func (model *Model) policyInput(event tea.KeyPressMsg) tea.Cmd {
	state := &model.policies
	if state.confirm != "" {
		handle := state.confirm
		state.confirm = ""
		if event.String() != "y" {
			state.report = "Kept " + model.policyName(handle)
			return nil
		}
		return model.unloadPolicy(handle)
	}
	switch event.String() {
	case keyEscape:
		state.editing = false
	case keyEnter:
		state.editing = false
		if strings.TrimSpace(state.draft) == "" {
			return nil
		}
		return model.runPolicyAction(state.action, strings.TrimSpace(state.draft))
	default:
		state.draft = editText(state.draft, event, maxPolicyPathBytes)
	}
	return nil
}

// runPolicyAction reads and checks a local policy file, then asks the broker to validate or load it.
func (model *Model) runPolicyAction(action policyAction, file string) tea.Cmd {
	if action == policyLoad && len(model.policyGrants().GetSources()) == 0 {
		model.policies.report = "Not granted: " + policyNotGranted
		return nil
	}
	if model.session == nil {
		return nil
	}
	model.policies.report = "Checking " + file
	broker, stamp, ctx := model.session.Client(), model.stamp(), model.session.Context()
	return func() tea.Msg {
		message := policyActionMsg{stamp: stamp, action: action, file: file}
		compiled, positions, problems, err := compilePolicyFile(file)
		message.problems = problems
		if err != nil || compiled == nil || hasErrors(problems) {
			message.err = err
			return message
		}
		timed, cancel := context.WithTimeout(ctx, policyCallTimeout)
		defer cancel()
		message.document = compiled.Document()
		if action == policyValidate {
			result, callErr := broker.ValidatePolicy(timed, message.document)
			message.err = callErr
			message.problems = mergeProblems(message.problems, locate(positions, result.GetDiagnostics(), false))
			message.problems = mergeProblems(message.problems, locate(positions, result.GetWarnings(), true))
			return message
		}
		loaded, callErr := broker.LoadPolicy(timed, message.document)
		if refused, ok := errors.AsType[*client.PolicyError](callErr); ok {
			message.problems = mergeProblems(message.problems, locate(positions, refused.Diagnostics, false))
			return message
		}
		message.loaded, message.err = loaded, callErr
		if loaded != nil {
			message.problems = mergeProblems(message.problems, locate(positions, loaded.Warnings, true))
		}
		return message
	}
}

func (model *Model) unloadPolicy(handle string) tea.Cmd {
	name := model.policyName(handle)
	model.policies.report = "Unloading " + name
	broker, stamp, ctx := model.session.Client(), model.stamp(), model.session.Context()
	return func() tea.Msg {
		timed, cancel := context.WithTimeout(ctx, policyCallTimeout)
		defer cancel()
		return policyActionMsg{stamp: stamp, unload: handle, file: name, err: broker.UnloadPolicy(timed, handle)}
	}
}

// acceptPolicyAction keeps the outcome of a validate, load or unload of this session even after a tab
// change, because the broker already acted on it; it then lists the loaded policies again.
func (model *Model) acceptPolicyAction(message *policyActionMsg) tea.Cmd {
	if !model.owns(message.stamp) || message.stamp.session != model.sessionEpoch {
		return nil
	}
	state := &model.policies
	state.problems = message.problems[:min(len(message.problems), maxPolicyProblems)]
	name := yamlload.Printable(message.file)
	switch {
	case message.err != nil:
		state.report = name + ": " + policyFailure(message.err)
	case message.unload != "":
		state.report = "Unloaded " + name + "; its records are gone from this session"
		state.forget(message.unload)
	case hasErrors(state.problems) && message.action == policyValidate:
		state.report = name + ": not valid for this broker and grant; problems: " +
			strconv.Itoa(errorCount(state.problems))
	case hasErrors(state.problems):
		state.report = name + ": nothing loaded; problems: " + strconv.Itoa(errorCount(state.problems))
	case message.action == policyValidate:
		state.report = name + ": valid"
		if warnings := len(state.problems); warnings != 0 {
			state.report += "; warnings: " + strconv.Itoa(warnings)
		}
	case message.loaded != nil:
		if state.local == nil {
			state.local = make(map[string]*localPolicy)
		}
		state.local[message.loaded.Handle] = &localPolicy{
			document: message.document, file: message.file, warnings: state.problems,
		}
		state.report = name + ": loaded; record types: " + strconv.Itoa(len(message.loaded.Probes)) + " · " +
			sessionOnlyText
	}
	if !model.bound || model.current().mode != policyRows {
		return nil
	}
	return model.start(true)
}

// forget drops what the console kept about an unloaded policy: its document, its last limitations, and
// the record type chosen for Policy records when it was one of its own.
func (state *policyState) forget(handle string) {
	delete(state.local, handle)
	for _, loaded := range state.loaded {
		if loaded.Handle != handle {
			continue
		}
		for _, capability := range loaded.Probes {
			probe := capability.GetDescriptor_().GetId()
			delete(state.limitations, probe)
			if state.probe == probe {
				state.probe = ""
			}
		}
	}
}

// mergeProblems adds the broker's diagnostics that the local compile did not already report.
func mergeProblems(problems, broker []policyProblem) []policyProblem {
	for _, problem := range broker {
		if !slices.ContainsFunc(problems, func(known policyProblem) bool {
			return known.text == problem.text && known.warning == problem.warning
		}) {
			problems = append(problems, problem)
		}
	}
	return problems
}

func hasErrors(problems []policyProblem) bool { return errorCount(problems) != 0 }

func errorCount(problems []policyProblem) int {
	count := 0
	for index := range problems {
		if !problems[index].warning {
			count++
		}
	}
	return count
}

// compilePolicyFile reads one bounded policy file and compiles it as the broker does. Problems carry the
// file, line, column and JSON Pointer.
func compilePolicyFile(file string) (*policy.Policy, *yamlload.Positions, []policyProblem, error) {
	handle, err := os.Open(file)
	if err != nil {
		return nil, nil, nil, err
	}
	data, err := io.ReadAll(io.LimitReader(handle, yamlload.MaxInputBytes+1))
	if closeErr := handle.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return nil, nil, nil, err
	}
	if len(data) > yamlload.MaxInputBytes {
		return nil, nil, nil, errors.New("the policy file is larger than 1 MiB")
	}
	document, positions, err := yamlload.Policy(file, data)
	if loadErr, ok := errors.AsType[*yamlload.Error](err); ok {
		return nil, nil, problemsOf(loadErr.Problems, false), nil
	}
	if err != nil {
		return nil, nil, nil, err
	}
	compiled, diagnostics := policy.Compile(document)
	problems := problemsOf(locateAll(positions, diagnostics), false)
	if compiled != nil {
		problems = append(problems, problemsOf(locateAll(positions, compiled.Warnings()), true)...)
	}
	return compiled, positions, problems, nil
}

func locateAll(positions *yamlload.Positions, diagnostics policy.Diagnostics) []yamlload.Problem {
	located := make([]yamlload.Problem, 0, len(diagnostics))
	for _, diagnostic := range diagnostics {
		located = append(located, positions.Locate(diagnostic))
	}
	return located
}

func problemsOf(located []yamlload.Problem, warning bool) []policyProblem {
	problems := make([]policyProblem, 0, len(located))
	for index := range located {
		problem := &located[index]
		message := problem.Message
		if problem.Pointer != "" {
			message = problem.Pointer + ": " + message
		}
		problems = append(problems, policyProblem{
			text: problem.String(),
			place: yamlload.Printable(filepath.Base(problem.File)) + ":" + strconv.Itoa(problem.Position.Line) + ":" +
				strconv.Itoa(problem.Position.Column),
			message: yamlload.Printable(message),
			code:    diagnosticCode(problem.Code),
			warning: warning,
		})
	}
	return problems
}

// locate places broker diagnostics at the lines of the local file they point into.
func locate(positions *yamlload.Positions, diagnostics []*pb.PolicyDiagnostic, warning bool) []policyProblem {
	located := make([]yamlload.Problem, 0, len(diagnostics))
	for _, diagnostic := range diagnostics {
		located = append(located, positions.Locate(policy.Diagnostic{
			Pointer: diagnostic.GetPointer(), Code: diagnostic.GetCode(), Message: diagnostic.GetMessage(),
		}))
	}
	return problemsOf(located, warning)
}

func diagnosticCode(code pb.DiagnosticCode) string {
	return strings.ToLower(strings.TrimPrefix(code.String(), "DIAGNOSTIC_CODE_"))
}

// choosePolicyProbe picks the record type that Policy records shows: the selected one, else the one
// already shown while its policy stays loaded, else the first loaded one.
func (model *Model) choosePolicyProbe() {
	state := &model.policies
	if row := model.selected(); row != nil && row.loaded != nil {
		state.probe = row.record.GetId()
		return
	}
	if state.probe != "" && state.loadedFor(state.probe) != nil {
		return
	}
	state.probe = ""
	for _, loaded := range state.loaded {
		if len(loaded.Probes) != 0 {
			state.probe = loaded.Probes[0].GetDescriptor_().GetId()
			return
		}
	}
}

func policyTitle(row *observationRow) string {
	switch {
	case row.message != nil:
		return "Policy record · " + recordTypeName(string(row.message.Descriptor().FullName()))
	case row.problem != nil && row.problem.warning:
		return "Policy warning"
	case row.problem != nil:
		return "Policy problem"
	case row.grant != nil:
		return "Collection grant · " + sourceKind(row.grant.GetKind())
	}
	return "Policy record type"
}

// policyEmpty says why Policies has no rows: an older broker, a failed list, or nothing loaded yet.
func (model *Model) policyEmpty() string {
	if model.policies.failure != "" {
		return model.policies.failure
	}
	if len(model.policyGrants().GetSources()) == 0 {
		return "Not granted: " + policyNotGranted + " · v validates a file"
	}
	return "No policy loaded in this session · l loads a policy file, v validates one"
}
