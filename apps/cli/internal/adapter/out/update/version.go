package update

import "github.com/phongsathornpt/protonman/packages/shared/releasever"

func NormalizeTag(version string) string { return releasever.NormalizeTag(version) }

func ValidateTag(version string) (string, error) { return releasever.ValidateTag(version) }

func Plain(version string) string { return releasever.Plain(version) }

func Compare(a, b string) int { return releasever.Compare(a, b) }
