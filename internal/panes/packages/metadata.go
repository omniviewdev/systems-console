package packages

import (
	"strconv"
	"time"

	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	minimumDisplayUnixSeconds = -62135596800
	maximumDisplayUnixSeconds = 253402300799
)

func (model *Model) appendPackageMetadata(lines []string, native *v1.InstalledPackage) []string {
	metadata := native.GetMetadata()
	lines = append(lines, "", model.theme.Heading.Render("Recorded metadata"),
		ui.Description(model.theme, "From", metadataProvenance(native.GetProvider())))
	before := len(lines)
	for _, field := range [...]struct {
		value *string
		label string
	}{
		{label: "Homepage", value: metadata.Homepage},
		{label: providerSourceLabel(native.GetProvider()), value: metadata.SourceName},
		{label: "Source ver", value: metadata.SourceVersion},
		{label: "Maintainer", value: metadata.Maintainer},
		{label: "Section", value: metadata.Section},
		{label: "Tap", value: metadata.SourceTap},
		{label: providerVersionLabel(native.GetProvider()), value: metadata.PackageManagerVersion},
		{label: "License", value: metadata.License},
	} {
		if field.value != nil {
			lines = append(lines, ui.Description(model.theme, field.label, optionalText(field.value)))
		}
	}
	if metadata.InstalledSizeBytes != nil {
		lines = append(lines, ui.Description(model.theme, "Size est.", ui.Bytes(metadata.GetInstalledSizeBytes())))
	}
	if metadata.InstalledOnRequest != nil {
		lines = append(lines, ui.Description(model.theme, "Requested", nativeBoolean(metadata.GetInstalledOnRequest())))
	}
	if metadata.InstalledAsDependency != nil {
		lines = append(
			lines,
			ui.Description(model.theme, "Dependency", nativeBoolean(metadata.GetInstalledAsDependency())),
		)
	}
	if metadata.InstalledAtUnixSeconds != nil {
		lines = append(
			lines,
			ui.Description(model.theme, "Installed", installedAtText(metadata.GetInstalledAtUnixSeconds())),
		)
	}
	if metadata.BuildAtUnixSeconds != nil {
		lines = append(lines, ui.Description(model.theme, "Built", installedAtText(metadata.GetBuildAtUnixSeconds())))
	}
	for _, field := range [...]struct {
		value *bool
		label string
	}{
		{label: "Bad files", value: metadata.BrokenFiles},
		{label: "Bad script", value: metadata.BrokenScripts},
		{label: "Bad xattrs", value: metadata.BrokenXattrs},
	} {
		if field.value != nil {
			render := ui.Description
			if *field.value {
				render = ui.DescriptionDanger
			}
			lines = append(lines, render(model.theme, field.label, nativeBoolean(*field.value)))
		}
	}
	if len(lines) == before {
		value := valueNotObserved
		if metadata.SourceCommit != nil {
			value = "Identity only · d"
		}
		lines = append(lines, ui.DescriptionWarning(model.theme, "Fields", value))
	}
	return lines
}

func metadataProvenance(provider string) string {
	switch provider {
	case providerDpkg:
		return "dpkg status fields"
	case providerHomebrew:
		return "installed Homebrew files"
	case providerAPK:
		return "APK installed database"
	default:
		return "native provider fields"
	}
}

func providerSourceLabel(provider string) string {
	if provider == providerAPK {
		return "Origin"
	}
	return "Source"
}

func providerVersionLabel(provider string) string {
	if provider == providerHomebrew {
		return "Brew"
	}
	return "Manager"
}

func nativeBoolean(value bool) string {
	if value {
		return "yes"
	}
	return "no"
}

func installedAtText(seconds int64) string {
	if seconds < minimumDisplayUnixSeconds || seconds > maximumDisplayUnixSeconds {
		return strconv.FormatInt(seconds, 10) + " Unix seconds"
	}
	return time.Unix(seconds, 0).UTC().Format(time.RFC3339)
}
