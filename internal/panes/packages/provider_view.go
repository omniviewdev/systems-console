package packages

import (
	"fmt"
	"strconv"
	"strings"

	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	maxProviderFields    = 64
	maxProviderSelectors = 4
)

const providerUnsupportedLabel = "unsupported"

func providerText(value string) string {
	if value == "" {
		return unknownValue
	}
	return boundedSafe(value, maxMetadataBytes)
}

func providerSupportLabel(support v1.PackageProviderSupport) string {
	switch support {
	case v1.PackageProviderSupport_PACKAGE_PROVIDER_SUPPORT_SUPPORTED:
		return "supported"
	case v1.PackageProviderSupport_PACKAGE_PROVIDER_SUPPORT_UNSUPPORTED:
		return providerUnsupportedLabel
	case v1.PackageProviderSupport_PACKAGE_PROVIDER_SUPPORT_UNSPECIFIED:
		return unknownValue
	default:
		return unknownValue
	}
}

func providerReadLabel(status v1.PackageProviderReadStatus) string {
	switch status {
	case v1.PackageProviderReadStatus_PACKAGE_PROVIDER_READ_STATUS_READABLE:
		return "readable"
	case v1.PackageProviderReadStatus_PACKAGE_PROVIDER_READ_STATUS_MISSING:
		return "missing"
	case v1.PackageProviderReadStatus_PACKAGE_PROVIDER_READ_STATUS_DENIED:
		return "denied"
	case v1.PackageProviderReadStatus_PACKAGE_PROVIDER_READ_STATUS_UNSUPPORTED:
		return providerUnsupportedLabel
	case v1.PackageProviderReadStatus_PACKAGE_PROVIDER_READ_STATUS_MALFORMED:
		return "malformed"
	case v1.PackageProviderReadStatus_PACKAGE_PROVIDER_READ_STATUS_RESOURCE_LIMIT:
		return "limit reached"
	case v1.PackageProviderReadStatus_PACKAGE_PROVIDER_READ_STATUS_UNSPECIFIED:
		return unknownValue
	default:
		return unknownValue
	}
}

func providerFieldLabel(support v1.PackageFieldSupport) string {
	switch support {
	case v1.PackageFieldSupport_PACKAGE_FIELD_SUPPORT_SUPPORTED:
		return "supported"
	case v1.PackageFieldSupport_PACKAGE_FIELD_SUPPORT_CONDITIONALLY_RECORDED:
		return "conditional"
	case v1.PackageFieldSupport_PACKAGE_FIELD_SUPPORT_UNSUPPORTED:
		return providerUnsupportedLabel
	case v1.PackageFieldSupport_PACKAGE_FIELD_SUPPORT_UNSPECIFIED:
		return unknownValue
	default:
		return unknownValue
	}
}

func (model *Model) providerSummary() string {
	browser := &model.providers
	label := "Providers"
	badge := ""
	switch {
	case browser.err != "":
		badge = model.theme.Danger.Render("UNAVAILABLE")
		if browser.snapshot.received {
			badge = model.theme.Danger.Render("STALE")
		}
	case browser.loading:
		badge = model.theme.Accent.Render("READING")
	case !browser.snapshot.received:
		badge = model.theme.Dim.Render("NOT READ")
	case browser.snapshot.partial || !browser.snapshot.complete:
		badge = model.theme.Warning.Render("PARTIAL")
	}
	if browser.snapshot.received {
		label = fmt.Sprintf("%d providers", browser.snapshot.Len())
	}
	if badge != "" {
		label = badge + " · " + label
	}
	if model.details {
		return label + " · ↑↓ scroll · d detail · Esc inventory"
	}
	return label + " · Enter fields · v inventory"
}

func (model *Model) providerBodyView() string {
	if model.details {
		return model.detailsView(model.width, model.bodyHeight())
	}
	var content string
	if model.providers.snapshot.Len() == 0 {
		content = model.theme.Dim.Render(model.emptyProviderLabel())
	} else {
		content = model.providers.table.View(model.theme, &model.providers.snapshot)
	}
	return ui.Frame(model.theme, "Providers · read-only", content, model.width, model.bodyHeight())
}

func (model *Model) emptyProviderLabel() string {
	browser := &model.providers
	switch {
	case browser.err != "":
		label := "Provider evidence unavailable"
		if browser.errCode == v1.Code_UNSUPPORTED || browser.errCode == v1.Code_NOT_FOUND ||
			browser.errCode == v1.Code_INCOMPATIBLE_VERSION {
			label = "Provider evidence unsupported by this broker"
		}
		if browser.snapshot.received {
			label = "Cached provider evidence is empty · STALE"
		}
		return label + "\n" + browser.err
	case browser.loading:
		return "Reading provider evidence…"
	case !browser.snapshot.received:
		return "Provider evidence not read"
	case browser.snapshot.partial || !browser.snapshot.complete:
		return "No provider instances observed · partial coverage"
	default:
		return "No provider instances within native coverage"
	}
}

func (model *Model) providerDetailLines() []string {
	provider := model.selectedProvider()
	if provider == nil {
		return strings.Split(model.emptyProviderLabel(), "\n")
	}
	lines := []string{
		"Family: " + providerText(provider.GetProviderFamily()),
		"Support: " + providerSupportLabel(provider.GetSupport()) +
			" · Read: " + providerReadLabel(provider.GetReadStatus()),
		"Installed format: " + providerText(provider.GetInstalledFormat()),
		"Engine: " + providerEngineText(provider),
	}
	if model.diagnostics {
		lines = append(lines,
			"Scope: "+providerText(provider.GetScope()),
			"Instance: "+providerText(provider.GetProviderInstanceId()),
			"Backend: "+providerText(provider.GetInventoryBackend()),
			"Read evidence ≠ management rights",
		)
	}
	if provider.EngineVersion != nil {
		lines = append(lines, "Version source: "+providerText(provider.GetEngineVersionSource()))
	}
	if model.providers.loading {
		lines = append(lines, "READING · cached evidence")
	}
	if model.providers.err != "" {
		lines = append(lines, "STALE · "+model.providers.err)
	}
	lines = appendProviderFields(lines, provider.GetFieldCapabilities(), model.diagnostics)
	lines = appendProviderLimits(lines, provider.GetLimits())
	if !model.diagnostics {
		return lines
	}
	lines = appendProviderLimitations(lines, provider.GetLimitations())
	return appendProviderLimitations(lines, model.providers.snapshot.limitations)
}

func providerEngineText(provider *v1.PackageProvider) string {
	if provider.EngineVersion == nil {
		return unknownValue
	}
	version := provider.GetEngineVersion()
	return optionalText(&version)
}

func appendProviderFields(lines []string, fields []*v1.PackageFieldCapability, diagnostics bool) []string {
	lines = append(lines, "", "Fields · support, not per-record presence")
	if len(fields) == 0 {
		return append(lines, "Field capabilities: unknown")
	}
	for _, field := range fields[:min(len(fields), maxProviderFields)] {
		if !diagnostics {
			lines = append(
				lines,
				fmt.Sprintf("%-32.32s  %s", providerText(field.GetField()), providerFieldLabel(field.GetSupport())),
			)
			continue
		}
		lines = append(lines, providerFieldLine(field))
		if limitation := field.GetLimitation(); limitation != "" {
			lines = append(lines, "  "+boundedSafe(limitation, maxMetadataBytes))
		}
	}
	if len(fields) > maxProviderFields {
		lines = append(lines, "Additional field capabilities omitted")
	}
	return lines
}

func providerFieldLine(field *v1.PackageFieldCapability) string {
	var line strings.Builder
	line.WriteString(providerText(field.GetField()))
	line.WriteString(" · ")
	line.WriteString(providerFieldLabel(field.GetSupport()))
	selectors := field.GetSelectors()
	if len(selectors) == 0 {
		line.WriteString(" · selectors: none")
		return line.String()
	}
	line.WriteString(" · fields: ")
	for index, selector := range selectors[:min(len(selectors), maxProviderSelectors)] {
		if index != 0 {
			line.WriteString(", ")
		}
		line.WriteString(providerText(selector))
	}
	if len(selectors) > maxProviderSelectors {
		line.WriteString(" · more selectors omitted")
	}
	return line.String()
}

func appendProviderLimits(lines []string, limits *v1.PackageProviderLimits) []string {
	lines = append(lines, "")
	if limits == nil {
		return append(lines, "Limits: unknown")
	}
	return append(lines,
		"Discovery: "+ui.Bytes(limits.GetDiscoveryReadBytes())+
			" · "+strconv.FormatUint(uint64(limits.GetMaxProviderInstances()), 10)+" instances max",
		"Inventory: "+ui.Bytes(limits.GetInventoryInputBytes())+" input · "+
			strconv.FormatUint(uint64(limits.GetInventoryRecords()), 10)+" records max",
		"Result: "+ui.Bytes(limits.GetInventoryResultBytes())+" max · "+
			strconv.FormatUint(uint64(limits.GetCollectionTimeoutMs()), 10)+" ms timeout",
	)
}

func appendProviderLimitations(lines, limitations []string) []string {
	if len(limitations) == 0 {
		return lines
	}
	lines = append(lines, "", "Limits / coverage:")
	for _, limitation := range limitations[:min(len(limitations), maxLimitations)] {
		lines = append(lines, boundedSafe(limitation, maxMetadataBytes))
	}
	if len(limitations) > maxLimitations {
		lines = append(lines, "Additional provider limitations omitted")
	}
	return lines
}

// appendProviderJoin uses only the opaque instance link, never family or display scope.
func (model *Model) appendProviderJoin(lines []string, native *v1.InstalledPackage) []string {
	lines = append(lines, "")
	instanceID := native.GetProviderInstanceId()
	if instanceID == "" {
		return append(lines, "Provider evidence: link not recorded")
	}
	if !model.providers.snapshot.received {
		if model.providers.err != "" {
			return append(lines, "Provider evidence: unavailable · v providers")
		}
		return append(lines, "Provider evidence: not requested · v providers")
	}
	if provider := model.providers.snapshot.instance(instanceID); provider != nil {
		return append(lines, model.providerJoinStatus(provider),
			"Installed format: "+providerText(provider.GetInstalledFormat()), "Engine: "+providerEngineText(provider))
	}
	if model.providers.err != "" {
		return append(lines, "Provider evidence: instance not observed · STALE")
	}
	if model.providers.snapshot.partial || !model.providers.snapshot.complete {
		return append(lines, "Provider evidence: instance not observed · partial coverage")
	}
	return append(lines, "Provider evidence: instance absent from loaded snapshot")
}

func (snapshot *providerSnapshot) instance(instanceID string) *v1.PackageProvider {
	for _, provider := range snapshot.entries {
		if provider.GetProviderInstanceId() == instanceID {
			return provider
		}
	}
	return nil
}

func (model *Model) providerJoinStatus(provider *v1.PackageProvider) string {
	status := "Provider evidence: " + providerReadLabel(provider.GetReadStatus()) +
		" / " + providerSupportLabel(provider.GetSupport())
	if model.providers.err != "" {
		return status + " · STALE"
	}
	if model.providers.snapshot.partial || !model.providers.snapshot.complete {
		return status + " · PARTIAL"
	}
	return status
}
