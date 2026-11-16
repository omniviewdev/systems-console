package packages

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"
	"google.golang.org/protobuf/proto"

	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	maxInventoryRecords     = 65536
	maxInventoryBytes       = 8 << 20
	maxInventoryPages       = 256
	maxLimitations          = 8
	maxMetadataBytes        = 512
	maxStateBytes           = 80
	maxPackageFieldBytes    = 1024
	maxRevisionDisplayBytes = 64
	maxDescriptionLines     = 8
	maxSummaryStates        = 4
	detailLineCapacity      = 32
	unknownValue            = "unknown"
	providerDpkg            = "dpkg"
	providerHomebrew        = "homebrew"
	providerAPK             = "apk"
	stateInstalled          = "installed"
	stateResidual           = "residual"
	stateBroken             = "broken"
)

type inventoryClient interface {
	Packages(context.Context) (*v1.Batch, error)
	Call(context.Context, *v1.Request) (*v1.Batch, error)
}

type providerScope struct {
	provider string
	scope    string
}

type packageEntry struct {
	native   *v1.InstalledPackage
	key      string
	recordID string
}

type stateCounts struct {
	labels     [maxSummaryStates]string
	totals     [maxSummaryStates]int
	additional int
}

type inventory struct {
	source        string
	entries       []packageEntry
	limitations   []string
	counts        stateCounts
	observed      int64
	received      bool
	complete      bool
	partial       bool
	coverageKnown bool
}

// readInventory follows only the native LIST continuation. It never watches,
// probes other providers, requests descriptions, or mutates native state.
func readInventory(ctx context.Context, sdk inventoryClient) (inventory, error) {
	batch, err := sdk.Packages(ctx)
	if err != nil {
		return inventory{}, err
	}
	reader := inventoryReader{
		seen:      make(map[string]struct{}),
		revisions: make(map[providerScope][]byte),
	}
	for page := range maxInventoryPages {
		if contextErr := ctx.Err(); contextErr != nil {
			return partialInventory(
				&reader.result,
				"Inventory read canceled or timed out before all pages arrived",
				contextErr,
			)
		}
		if pageErr := reader.appendPage(batch); pageErr != nil {
			return partialInventory(&reader.result, pageErr.Error(), pageErr)
		}
		next := batch.GetNextCursor()
		if next == "" {
			return reader.result, nil
		}
		if continuationErr := reader.checkContinuation(next, len(batch.GetRecords()), page); continuationErr != nil {
			return partialInventory(&reader.result, continuationErr.Error(), continuationErr)
		}
		reader.cursor = next
		batch, err = sdk.Call(ctx, &v1.Request{Probe: "packages", Operation: v1.Operation_LIST, Cursor: next})
		if err != nil {
			return partialInventory(&reader.result, "Native continuation failed: "+err.Error(), err)
		}
	}
	return partialInventory(&reader.result, "console page bound reached; remaining entries not loaded", nil)
}

// inventoryReader commits bounded pages while retaining cross-page native identity
// and weak revision evidence. It owns no broker subscription or native cursor.
type inventoryReader struct {
	seen         map[string]struct{}
	revisions    map[providerScope][]byte
	cursor       string
	result       inventory
	encodedBytes int
}

func (reader *inventoryReader) appendPage(batch *v1.Batch) error {
	if err := validatePage(batch); err != nil {
		return err
	}
	pageBytes := proto.Size(batch)
	if len(reader.result.entries)+len(batch.GetRecords()) > maxInventoryRecords ||
		reader.encodedBytes+pageBytes > maxInventoryBytes {
		return errors.New("console inventory bound reached: 65536 entries or 8 MiB; remaining entries not loaded")
	}
	reader.encodedBytes += pageBytes
	if err := reader.result.mergeMetadata(batch.GetMetadata()); err != nil {
		return err
	}
	reader.result.mergeVisibility(batch)
	for _, record := range batch.GetRecords() {
		if err := reader.appendRecord(record); err != nil {
			return err
		}
	}
	return nil
}

func (reader *inventoryReader) appendRecord(record *v1.Record) error {
	native := record.GetInstalledPackage()
	providerKey := providerScope{provider: native.GetProvider(), scope: native.GetScope()}
	if revision, ok := reader.revisions[providerKey]; ok && !bytes.Equal(revision, native.GetProviderRevision()) {
		return errors.New("weak provider revision changed while paging; inventory is not a coherent replacement")
	}
	reader.revisions[providerKey] = native.GetProviderRevision()
	key := qualifiedKey(native.GetProvider(), native.GetScope(), native.GetNativeId())
	if _, duplicate := reader.seen[key]; duplicate {
		return errors.New("duplicate native package identity while paging; reread explicitly")
	}
	reader.seen[key] = struct{}{}
	reader.result.entries = append(reader.result.entries, packageEntry{
		key: key, recordID: record.GetId(), native: native,
	})
	reader.result.count(native)
	return nil
}

func (reader *inventoryReader) checkContinuation(next string, records, page int) error {
	if next == reader.cursor || records == 0 {
		return errors.New("native continuation made no progress; remaining entries not loaded")
	}
	if page == maxInventoryPages-1 {
		return errors.New("console page bound reached; remaining entries not loaded")
	}
	return nil
}

func (result *inventory) mergeMetadata(metadata *v1.Metadata) error {
	coverageKnown := metadata != nil && metadata.EnumerationComplete != nil
	if !result.received {
		result.received = true
		result.source = boundedSafe(metadata.GetSource(), maxMetadataBytes)
		result.observed = metadata.GetObservedUnixNano()
		result.coverageKnown = coverageKnown
		result.complete = coverageKnown && metadata.GetEnumerationComplete()
		return nil
	}
	if result.source != boundedSafe(metadata.GetSource(), maxMetadataBytes) {
		return errors.New("native provider changed while paging; reread explicitly")
	}
	result.complete = result.complete && metadata.GetEnumerationComplete()
	result.coverageKnown = result.coverageKnown && coverageKnown
	if metadata.GetObservedUnixNano() <= 0 || result.observed <= 0 {
		result.observed = 0
	} else {
		result.observed = min(result.observed, metadata.GetObservedUnixNano())
	}
	return nil
}

func (result *inventory) mergeVisibility(batch *v1.Batch) {
	metadata := batch.GetMetadata()
	result.partial = result.partial || metadata.GetPartial() || batch.GetSyncState() == v1.SyncState_PARTIAL ||
		batch.GetLost() != 0
	if metadata.GetSource() == "" {
		result.partial, result.complete = true, false
		result.addLimitation("Provider provenance is missing; empty entries do not prove an available inventory")
	}
	if batch.GetLost() != 0 || batch.GetSyncState() == v1.SyncState_GAP_DETECTED ||
		batch.GetSyncState() == v1.SyncState_SYNC_RESYNC_REQUIRED {
		result.partial, result.complete = true, false
		result.addLimitation("Native package continuity is unavailable; enumeration is not a complete replacement")
	}
	for _, limitation := range metadata.GetLimitations() {
		result.addLimitation(limitation)
	}
}

func validatePage(batch *v1.Batch) error {
	if batch == nil || batch.GetFilesystem() != nil || batch.GetServiceControl() != nil {
		return errors.New("invalid package inventory result")
	}
	for _, record := range batch.GetRecords() {
		native := record.GetInstalledPackage()
		if record.GetId() == "" || native == nil || native.GetProvider() == "" || native.GetScope() == "" ||
			native.GetNativeId() == "" ||
			native.GetName() == "" {
			return errors.New("package inventory contains an incomplete identity")
		}
	}
	return nil
}

func partialInventory(result *inventory, limitation string, cause error) (inventory, error) {
	if !result.received {
		if cause != nil {
			return *result, cause
		}
		return *result, errors.New(limitation)
	}
	result.partial, result.complete, result.coverageKnown = true, false, true
	if len(result.limitations) >= maxLimitations {
		result.limitations = result.limitations[:maxLimitations-1]
	}
	result.addLimitation(limitation)
	return *result, nil
}

func (result *inventory) addLimitation(text string) {
	text = boundedSafe(text, maxMetadataBytes)
	if slices.Contains(result.limitations, text) {
		return
	}
	if len(result.limitations) < maxLimitations {
		result.limitations = append(result.limitations, text)
	} else {
		result.limitations[maxLimitations-1] = "Additional native limitations omitted by console metadata bound"
	}
}

func qualifiedKey(provider, scope, nativeID string) string {
	return strconv.Itoa(len(provider)) + ":" + provider + strconv.Itoa(len(scope)) + ":" + scope + nativeID
}

func (result *inventory) count(native *v1.InstalledPackage) {
	label := tableState(native)
	for index, existing := range result.counts.labels {
		if existing == "" || existing == label {
			result.counts.labels[index] = label
			result.counts.totals[index]++
			return
		}
	}
	result.counts.additional++
}

func stateClass(native *v1.InstalledPackage) string {
	if native.GetProvider() == providerAPK && native.GetErrorState() != "" {
		return stateBroken
	}
	if native.GetProvider() != providerDpkg {
		if native.GetState() == "" {
			return unknownValue
		}
		return native.GetState()
	}
	if native.GetErrorState() != "" && native.GetErrorState() != "ok" {
		return stateBroken
	}
	switch native.GetState() {
	case stateInstalled:
		return stateInstalled
	case "config-files":
		return stateResidual
	case "half-installed", "half-configured":
		return stateBroken
	default:
		return "other"
	}
}

func stateLabel(native *v1.InstalledPackage) string {
	if native.GetProvider() != providerDpkg {
		return optionalNativeState(native.GetState())
	}
	class := stateClass(native)
	if class == stateBroken {
		return "broken · " + boundedSafe(
			native.GetState(),
			maxStateBytes,
		) + " / " + boundedSafe(
			native.GetErrorState(),
			maxStateBytes,
		)
	}
	switch class {
	case stateResidual:
		return "residual config files"
	case stateInstalled:
		if native.GetDesiredState() == "hold" {
			return "installed (held)"
		}
		return stateInstalled
	default:
		if native.GetState() == "" {
			return unknownValue
		}
		return "not fully installed · " + boundedSafe(native.GetState(), maxStateBytes)
	}
}

func matches(native *v1.InstalledPackage, query string) bool {
	if query == "" {
		return true
	}
	fields := [...]string{
		native.GetName(),
		native.GetVersion(),
		native.GetArchitecture(),
		native.GetState(),
		native.GetProvider(),
		native.GetScope(),
		native.GetNativeId(),
		native.GetNativeKind(),
		native.GetDesiredState(),
		native.GetErrorState(),
		stateClass(native),
	}
	for _, field := range fields {
		if strings.Contains(strings.ToLower(field), query) {
			return true
		}
	}
	return false
}

type packageRows struct{ entries []*packageEntry }

func (rows *packageRows) Len() int             { return len(rows.entries) }
func (rows *packageRows) Key(index int) string { return rows.entries[index].key }
func (rows *packageRows) Cells(index int, cells []string) {
	native := rows.entries[index].native
	cells[0] = boundedSafe(native.GetName(), maxPackageFieldBytes)
	cells[1] = tableOptionalText(native.Version)
	cells[2] = tableOptionalText(native.Architecture)
	cells[3] = tableState(native)
}

func tableOptionalText(value *string) string {
	if value == nil {
		return unknownValue
	}
	return optionalText(value)
}

func tableState(native *v1.InstalledPackage) string {
	switch stateClass(native) {
	case stateBroken:
		return stateBroken
	case stateResidual:
		return stateResidual
	case stateInstalled:
		return stateLabel(native)
	default:
		if native.GetState() == "" {
			return unknownValue
		}
		return boundedSafe(native.GetState(), maxStateBytes)
	}
}

func boundedSafe(text string, limit int) string {
	if len(text) > limit {
		return ui.Safe(text[:limit]) + "…"
	}
	return ui.Safe(text)
}

func optionalText(value *string) string {
	if value == nil {
		return valueNotObserved
	}
	if *value == "" {
		return "(empty)"
	}
	return boundedSafe(*value, maxPackageFieldBytes)
}

func (result *inventory) providerLabel() string {
	if result.source == "" {
		return unknownValue
	}
	return boundedSafe(result.source, maxMetadataBytes)
}

func (result *inventory) coverageText() string {
	coverage := unknownValue
	if result.coverageKnown {
		coverage = "incomplete"
		if result.complete {
			coverage = "complete"
		}
	}
	if result.partial {
		coverage += " · PARTIAL"
	}
	return coverage
}

func (result *inventory) ageText(now time.Time) string {
	if result.observed <= 0 {
		return unknownValue
	}
	observed := time.Unix(0, result.observed)
	if observed.After(now) {
		return observed.UTC().Format(time.RFC3339) + " · clock ahead"
	}
	return now.Sub(observed).Truncate(time.Second).String() +
		" · " + observed.UTC().Format(time.RFC3339)
}

func (model *Model) detailLines() []string {
	entry := model.selectedEntry()
	if entry == nil {
		return []string{ui.DescriptionWarning(model.theme, "Inventory", model.emptyInventoryLabel())}
	}
	native := entry.native
	if inspection := model.selectedInspection(); inspection != nil && inspection.native != nil {
		native = inspection.native
	}
	lines := model.appendPackageDetails(make([]string, 0, detailLineCapacity), native)
	if model.providers.snapshot.received {
		lines = model.appendProviderJoin(lines, native)
	}
	return model.appendInspectionStatus(lines)
}

func (model *Model) diagnosticsLines() []string {
	lines := make([]string, 0, detailLineCapacity)
	lines = append(lines, model.theme.Heading.Render("Installed inventory"),
		ui.Description(model.theme, "Provider", model.inventory.providerLabel()))
	coverage := ui.Description
	if !model.inventory.coverageKnown || !model.inventory.complete || model.inventory.partial {
		coverage = ui.DescriptionWarning
	}
	lines = append(lines, coverage(model.theme, "Coverage", model.inventory.coverageText()),
		ui.Description(model.theme, "Observed", model.inventory.ageText(time.Now())))
	if model.loading {
		lines = append(lines, ui.Description(model.theme, "Read", "Reading native database…"))
	}
	if model.err != "" {
		lines = append(lines, ui.DescriptionDanger(model.theme, "Error", model.err))
	}
	lines = model.appendDetailLimitations(lines, model.inventory.limitations)
	if model.rows.Len() != 0 {
		native := model.rows.entries[model.table.Index()].native
		if inspection := model.selectedInspection(); inspection != nil && inspection.native != nil {
			native = inspection.native
			lines = append(lines, "", model.theme.Heading.Render("Selected read"),
				ui.Description(model.theme, "Relation", "Separate from loaded inventory"))
			lines = model.appendDetailLimitations(lines, inspection.limitations)
		}
		lines = model.appendPackageDiagnostics(lines, native)
		lines = model.appendProviderJoin(lines, native)
	}
	return lines
}

func (model *Model) appendPackageDetails(lines []string, native *v1.InstalledPackage) []string {
	lines = append(lines,
		model.theme.Heading.Render(boundedSafe(native.GetName(), maxPackageFieldBytes)),
		ui.Description(model.theme, "Version", optionalText(native.Version)),
		ui.Description(model.theme, "Arch", optionalText(native.Architecture)),
		model.packageStateLine(native),
	)
	kind := ui.Description
	if native.GetNativeKind() == "" {
		kind = ui.DescriptionWarning
	}
	lines = append(lines, kind(model.theme, "Kind", optionalNativeState(native.GetNativeKind())))
	if desired := native.GetDesiredState(); (desired != "" || native.GetProvider() == providerDpkg) &&
		(desired != "install" || native.GetState() != stateInstalled) {
		lines = append(lines, ui.DescriptionWarning(model.theme, "Wanted", optionalNativeState(desired)))
	}
	if nativeError := native.GetErrorState(); nativeError != "ok" &&
		(nativeError != "" || native.GetProvider() == providerDpkg) {
		render := ui.DescriptionWarning
		if stateClass(native) == stateBroken {
			render = ui.DescriptionDanger
		}
		lines = append(lines, render(model.theme, "Error", optionalNativeState(nativeError)))
	}
	if native.GetMetadata() != nil {
		lines = model.appendPackageMetadata(lines, native)
	}
	if native.Description != nil {
		lines = append(lines, "", model.theme.Heading.Render("Description"))
		description := native.GetDescription()
		if description == "" {
			description = "(empty)"
		}
		for line := range strings.SplitSeq(ui.SafeLines(description, maxDescriptionLines), "\n") {
			lines = append(lines, ui.Description(model.theme, "", line))
		}
	}
	return lines
}

func (model *Model) packageStateLine(native *v1.InstalledPackage) string {
	value := optionalNativeState(native.GetState())
	switch stateClass(native) {
	case stateBroken:
		return ui.DescriptionDanger(model.theme, "State", value)
	case stateResidual:
		return ui.DescriptionWarning(model.theme, "State", value)
	case stateInstalled:
		return ui.DescriptionSuccess(model.theme, "State", value)
	default:
		if native.GetState() == "" {
			return ui.DescriptionWarning(model.theme, "State", value)
		}
		return ui.Description(model.theme, "State", value)
	}
}

func (model *Model) appendPackageDiagnostics(lines []string, native *v1.InstalledPackage) []string {
	lines = append(lines, "", model.theme.Heading.Render("Native identity"),
		ui.Description(model.theme, "Provider", providerText(native.GetProvider())),
		ui.Description(model.theme, "Scope", providerText(native.GetScope())),
		ui.Description(model.theme, "Native ID", boundedSafe(native.GetNativeId(), maxPackageFieldBytes)),
		ui.Description(model.theme, "Instance", providerText(native.GetProviderInstanceId())),
		ui.Description(model.theme, "Revision", packageRevisionText(native)),
		ui.DescriptionWarning(model.theme, "Evidence", "Weak observation; not an immutable snapshot"),
	)
	metadata := native.GetMetadata()
	if metadata != nil && metadata.SourceCommit != nil {
		lines = append(lines, ui.Description(model.theme, "Commit", optionalText(metadata.SourceCommit)))
	}
	if metadata != nil && metadata.InstalledSizeBytes != nil {
		source := "Recorded estimate; not disk usage"
		if native.GetProvider() == providerDpkg {
			source = "dpkg Installed-Size; not disk usage"
		}
		lines = append(lines, ui.Description(model.theme, "Size src", source))
	}
	if metadata != nil && metadata.PackageManagerVersion != nil {
		lines = append(lines, ui.Description(model.theme, "Manager", optionalText(metadata.PackageManagerVersion)),
			ui.DescriptionWarning(model.theme, "Version", "Recorded metadata; not the current engine"))
	}
	if metadata != nil &&
		(metadata.BrokenFiles != nil || metadata.BrokenScripts != nil || metadata.BrokenXattrs != nil) {
		lines = append(lines, ui.DescriptionWarning(model.theme, "APK flags", "Recorded bits; not an integrity check"))
	}
	return lines
}

func packageRevisionText(native *v1.InstalledPackage) string {
	revision := native.GetProviderRevision()
	if len(revision) == 0 {
		return valueNotObserved
	}
	value := hex.EncodeToString(revision[:min(len(revision), maxRevisionDisplayBytes)])
	if len(revision) > maxRevisionDisplayBytes {
		value += "…"
	}
	return value
}

func optionalNativeState(value string) string {
	if value == "" {
		return unknownValue
	}
	return boundedSafe(value, maxMetadataBytes)
}

// Keep the real SDK's typed one-page API coupled to the inventory reader.
var _ inventoryClient = (*client.Client)(nil)
