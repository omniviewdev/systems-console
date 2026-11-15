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

func appendPackageMetadata(lines []string, native *v1.InstalledPackage) []string {
	metadata := native.GetMetadata()
	lines = append(lines, "", metadataProvenance(native.GetProvider()))
	before := len(lines)
	for _, field := range [...]struct {
		value *string
		label string
	}{
		{label: "Homepage", value: metadata.Homepage},
		{label: "Source", value: metadata.SourceName},
		{label: "Source version", value: metadata.SourceVersion},
		{label: "Maintainer", value: metadata.Maintainer},
		{label: "Section", value: metadata.Section},
		{label: "Tap", value: metadata.SourceTap},
		{label: providerVersionLabel(native.GetProvider()), value: metadata.PackageManagerVersion},
	} {
		if field.value != nil {
			lines = append(lines, field.label+": "+optionalText(field.value))
		}
	}
	if metadata.InstalledSizeBytes != nil {
		lines = append(lines, "Size estimate: "+ui.Bytes(metadata.GetInstalledSizeBytes()))
		if native.GetProvider() == providerDpkg {
			lines = append(lines, "dpkg Installed-Size; not disk usage")
		} else {
			lines = append(lines, "Recorded estimate; not disk usage")
		}
	}
	if metadata.InstalledOnRequest != nil {
		lines = append(lines, "On request: "+nativeBoolean(metadata.GetInstalledOnRequest()))
	}
	if metadata.InstalledAsDependency != nil {
		lines = append(lines, "As dependency: "+nativeBoolean(metadata.GetInstalledAsDependency()))
	}
	if metadata.InstalledAtUnixSeconds != nil {
		lines = append(lines, "Installed: "+installedAtText(metadata.GetInstalledAtUnixSeconds()))
	}
	if len(lines) == before {
		lines = append(lines, "Optional fields: not observed")
	}
	return lines
}

func metadataProvenance(provider string) string {
	switch provider {
	case providerDpkg:
		return "Metadata: dpkg status fields"
	case providerHomebrew:
		return "Metadata: installed Homebrew files"
	default:
		return "Metadata: native provider fields"
	}
}

func providerVersionLabel(provider string) string {
	if provider == providerHomebrew {
		return "Recorded Homebrew"
	}
	return "Manager version"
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
