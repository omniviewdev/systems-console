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
		content = model.theme.Dim.Render(ui.SafeLines(model.emptyProviderLabel(), maxDescriptionLines))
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
		return []string{ui.DescriptionWarning(model.theme, "Providers", model.emptyProviderLabel())}
	}
	support := ui.DescriptionWarning
	if provider.GetSupport() == v1.PackageProviderSupport_PACKAGE_PROVIDER_SUPPORT_SUPPORTED {
		support = ui.DescriptionSuccess
	}
	read := ui.DescriptionWarning
	switch provider.GetReadStatus() {
	case v1.PackageProviderReadStatus_PACKAGE_PROVIDER_READ_STATUS_READABLE:
		read = ui.DescriptionSuccess
	case v1.PackageProviderReadStatus_PACKAGE_PROVIDER_READ_STATUS_DENIED,
		v1.PackageProviderReadStatus_PACKAGE_PROVIDER_READ_STATUS_MALFORMED:
		read = ui.DescriptionDanger
	case v1.PackageProviderReadStatus_PACKAGE_PROVIDER_READ_STATUS_UNSPECIFIED,
		v1.PackageProviderReadStatus_PACKAGE_PROVIDER_READ_STATUS_MISSING,
		v1.PackageProviderReadStatus_PACKAGE_PROVIDER_READ_STATUS_UNSUPPORTED,
		v1.PackageProviderReadStatus_PACKAGE_PROVIDER_READ_STATUS_RESOURCE_LIMIT:
		read = ui.DescriptionWarning
	}
	engine := ui.Description
	if provider.EngineVersion == nil {
		engine = ui.DescriptionWarning
	}
	lines := []string{
		model.theme.Heading.Render(providerText(provider.GetProviderFamily())),
		support(model.theme, "Support", providerSupportLabel(provider.GetSupport())),
		read(model.theme, "Read", providerReadLabel(provider.GetReadStatus())),
		ui.Description(model.theme, "Format", providerText(provider.GetInstalledFormat())),
		engine(model.theme, "Engine", providerEngineText(provider)),
	}
	if model.providers.loading {
		lines = append(lines, ui.Description(model.theme, "Read", "READING · cached evidence"))
	}
	if model.providers.err != "" {
		lines = append(lines, ui.DescriptionDanger(model.theme, "STALE", model.providers.err))
	}
	lines = model.appendProviderFields(lines, provider.GetFieldCapabilities(), model.diagnostics)
	if !model.diagnostics {
		return lines
	}
	lines = append(lines, "", model.theme.Heading.Render("Native identity"),
		ui.Description(model.theme, "Scope", providerText(provider.GetScope())),
		ui.Description(model.theme, "Instance", providerText(provider.GetProviderInstanceId())),
		ui.Description(model.theme, "Backend", providerText(provider.GetInventoryBackend())),
		ui.DescriptionWarning(model.theme, "Authority", "Read evidence ≠ management rights"),
	)
	if provider.EngineVersion != nil {
		lines = append(
			lines,
			ui.Description(model.theme, "Engine src", providerText(provider.GetEngineVersionSource())),
		)
	}
	lines = model.appendProviderLimits(lines, provider.GetLimits())
	lines = model.appendDetailLimitations(lines, provider.GetLimitations())
	return model.appendDetailLimitations(lines, model.providers.snapshot.limitations)
}

func providerEngineText(provider *v1.PackageProvider) string {
	if provider.EngineVersion == nil {
		return unknownValue
	}
	version := provider.GetEngineVersion()
	return optionalText(&version)
}

func (model *Model) appendProviderFields(
	lines []string,
	fields []*v1.PackageFieldCapability,
	diagnostics bool,
) []string {
	lines = append(lines, "", model.theme.Heading.Render("Field support"))
	if diagnostics {
		lines = append(lines, ui.DescriptionWarning(model.theme, "Presence", "Capability, not per-record presence"))
	}
	if len(fields) == 0 {
		return append(lines, ui.DescriptionWarning(model.theme, "Fields", unknownValue))
	}
	for _, field := range fields[:min(len(fields), maxProviderFields)] {
		lines = append(lines, model.providerFieldLine(field))
		if !diagnostics {
			continue
		}
		selectors := field.GetSelectors()
		value := "none"
		if len(selectors) != 0 {
			var selected strings.Builder
			for index, selector := range selectors[:min(len(selectors), maxProviderSelectors)] {
				if index != 0 {
					selected.WriteString(", ")
				}
				selected.WriteString(providerText(selector))
			}
			value = selected.String()
			if len(selectors) > maxProviderSelectors {
				value += " · more omitted"
			}
		}
		lines = append(lines, ui.Description(model.theme, "Selectors", value))
		if limitation := field.GetLimitation(); limitation != "" {
			lines = append(
				lines,
				ui.DescriptionWarning(model.theme, "Limit", boundedSafe(limitation, maxMetadataBytes)),
			)
		}
	}
	if len(fields) > maxProviderFields {
		lines = append(lines, ui.DescriptionWarning(model.theme, "Fields", "Additional capabilities omitted"))
	}
	return lines
}

func (model *Model) providerFieldLine(field *v1.PackageFieldCapability) string {
	style := model.theme.Warning
	if field.GetSupport() == v1.PackageFieldSupport_PACKAGE_FIELD_SUPPORT_SUPPORTED {
		style = model.theme.Success
	}
	return ui.Description(model.theme, "Field", providerText(field.GetField())) +
		" · " + style.Render(providerFieldLabel(field.GetSupport()))
}

func (model *Model) appendProviderLimits(lines []string, limits *v1.PackageProviderLimits) []string {
	lines = append(lines, "", model.theme.Heading.Render("Read budgets"))
	if limits == nil {
		return append(lines, ui.DescriptionWarning(model.theme, "Limits", unknownValue))
	}
	return append(lines,
		ui.Description(model.theme, "Discovery", ui.Bytes(limits.GetDiscoveryReadBytes())+
			" · "+strconv.FormatUint(uint64(limits.GetMaxProviderInstances()), 10)+" instances max"),
		ui.Description(model.theme, "Inventory", ui.Bytes(limits.GetInventoryInputBytes())+" input · "+
			strconv.FormatUint(uint64(limits.GetInventoryRecords()), 10)+" records max"),
		ui.Description(model.theme, "Result", ui.Bytes(limits.GetInventoryResultBytes())+" max · "+
			strconv.FormatUint(uint64(limits.GetCollectionTimeoutMs()), 10)+" ms timeout"),
	)
}

func (model *Model) appendDetailLimitations(lines, limitations []string) []string {
	if len(limitations) == 0 {
		return lines
	}
	lines = append(lines, "", model.theme.Heading.Render("Limitations"))
	for _, limitation := range limitations[:min(len(limitations), maxLimitations)] {
		lines = append(lines, ui.DescriptionWarning(model.theme, "Limit", boundedSafe(limitation, maxMetadataBytes)))
	}
	if len(limitations) > maxLimitations {
		lines = append(lines, ui.DescriptionWarning(model.theme, "Limits", "Additional limitations omitted"))
	}
	return lines
}

// appendProviderJoin uses only the opaque instance link, never family or display scope.
func (model *Model) appendProviderJoin(lines []string, native *v1.InstalledPackage) []string {
	lines = append(lines, "")
	instanceID := native.GetProviderInstanceId()
	if instanceID == "" {
		return append(lines, ui.DescriptionWarning(model.theme, "Provider", "Link not recorded"))
	}
	if !model.providers.snapshot.received {
		if model.providers.err != "" {
			return append(lines, ui.DescriptionWarning(model.theme, "Provider", "Unavailable · v providers"))
		}
		return append(lines, ui.DescriptionWarning(model.theme, "Provider", "Not requested · v providers"))
	}
	if provider := model.providers.snapshot.instance(instanceID); provider != nil {
		render := ui.DescriptionWarning
		if provider.GetReadStatus() == v1.PackageProviderReadStatus_PACKAGE_PROVIDER_READ_STATUS_READABLE &&
			provider.GetSupport() == v1.PackageProviderSupport_PACKAGE_PROVIDER_SUPPORT_SUPPORTED &&
			model.providers.err == "" && model.providers.snapshot.complete && !model.providers.snapshot.partial {
			render = ui.Description
		}
		lines = append(lines, render(model.theme, "Provider", model.providerJoinStatus(provider)))
		if model.diagnostics {
			lines = append(lines, ui.Description(model.theme, "Format", providerText(provider.GetInstalledFormat())),
				ui.Description(model.theme, "Engine", providerEngineText(provider)))
		}
		return lines
	}
	if model.providers.err != "" {
		return append(lines, ui.DescriptionWarning(model.theme, "Provider", "Instance not observed · STALE"))
	}
	if model.providers.snapshot.partial || !model.providers.snapshot.complete {
		return append(lines, ui.DescriptionWarning(model.theme, "Provider", "Instance not observed · partial coverage"))
	}
	return append(lines, ui.DescriptionWarning(model.theme, "Provider", "Instance absent from loaded snapshot"))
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
	status := providerReadLabel(provider.GetReadStatus()) + " / " + providerSupportLabel(provider.GetSupport())
	if model.providers.err != "" {
		return status + " · STALE"
	}
	if model.providers.snapshot.partial || !model.providers.snapshot.complete {
		return status + " · PARTIAL"
	}
	return status
}
