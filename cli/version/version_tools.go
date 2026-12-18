package version

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	goVersion "github.com/hashicorp/go-version"

	"github.com/tarantool/tt/sdk"
	"github.com/tarantool/tt/v3/cli/util"
)

var (
	errFailedToParseVersionFormatIsNotValid = errors.New("failed to parse version ")
	errHashHasAWrongFormat                  = errors.New("hash ")
	errVersionDoesNotMatchSemanticFormat    = errors.New("the version of ")
	errUnknownReleaseType                   = errors.New("unknown release type ")
)

func newInvalidVersionError(version string) error {
	return fmt.Errorf("%w%q: format is not valid",
		errFailedToParseVersionFormatIsNotValid, version)
}

type ReleaseType uint16

const (
	TypeNightly ReleaseType = iota
	TypeAlpha
	TypeBeta
	TypeRC
	TypeRelease
)

const (
	// CliSeparator is used in commands to specify version. E.g: program=version.
	CliSeparator = "="
	// FsSeparator is used in file names to specify version. E.g: program_version.
	FsSeparator          = "_"
	optionalVersionParts = 3
	semanticVersionParts = 3
)

type Release struct {
	Type ReleaseType
	Num  uint64
	str  string
}

// newRelease create new Release base on passed data. sep is what separates
// the type from the number: "" in Tarantool's rc2, "." in semver's alpha.2;
// the string of the release keeps it.
func newRelease(release, sep, releaseNum string) (Release, error) {
	newRelease := Release{Type: TypeRelease, Num: 0, str: release}
	if release != "" {
		switch release {
		case "rc":
			newRelease.Type = TypeRC
		case "alpha":
			newRelease.Type = TypeAlpha
		case "beta":
			newRelease.Type = TypeBeta
		case "entrypoint":
			newRelease.Type = TypeNightly
		default:
			return newRelease, fmt.Errorf("%w%q", errUnknownReleaseType, release)
		}

		if releaseNum != "" {
			var err error

			newRelease.Num, err = util.AtoiUint64(releaseNum)
			if err != nil {
				return newRelease, fmt.Errorf("bad release number format %q: %w", releaseNum, err)
			}

			newRelease.str += sep + releaseNum
		}
	}

	return newRelease, nil
}

func (release Release) String() string {
	return release.str
}

type Version struct {
	Major      uint64  // Major.
	Minor      uint64  // Minor.
	Patch      uint64  // Patch.
	Additional uint64  // Additional commits.
	Revision   uint64  // Revision number.
	Release    Release // Release type.
	Hash       string  // Commit hash.
	Str        string  // String representation.
	Tarball    string  // Tarball name.
	BuildName  string  // Custom build name.
}

func createVersionRegexp(isStrict bool) *regexp.Regexp {
	// Part 1 (optional) -> custom build name, started with letter (not digit)
	// Part 2 (optional) -> gc suffix,
	// Part 3            -> major.minor.patch version number,
	// Part 4 (optional) -> release type and number, as Tarantool names it (rc2)
	//                      or as semver does, the way tt tags are (alpha.2),
	// Part 5 (optional) -> additional commits,
	// Part 6 (optional) -> commit hash and revision.
	// GC suffix is not saved, since it is not part of version.
	matchString := `^((?P<buildName>[^\d\.\+-].*)-)?` +
		`v?(?:(?P<major>\d+)){1}(?:\.(?P<minor>\d+)){1}(?:\.(?P<patch>\d+)){1}` +
		`(?:-(?P<release>entrypoint|rc|alpha|beta)` +
		`(?:(?P<releaseSep>\.)?(?P<releaseNum>\d+))?)?` +
		`(?:-(?P<additional>\d+))?` +
		`(?:-(?P<hash>g[a-f0-9]+))?(?:-r(?P<revision>\d+))?` +
		`(?:-(?:gc64|nogc64)(?:-debug)?|-debug)?$`
	if !isStrict {
		matchString = strings.Replace(matchString, "{1}", "?", optionalVersionParts)
	}

	return regexp.MustCompile(matchString)
}

func matchVersionParts(version string, isStrict bool) (map[string]string, error) {
	re := createVersionRegexp(isStrict)
	matches := util.FindNamedMatches(re, version)

	if len(matches) == 0 {
		return nil, newInvalidVersionError(version)
	}

	return matches, nil
}

// Parse parses a version string and return the version value it represents.
func Parse(verStr string) (Version, error) {
	var version Version

	matches, err := matchVersionParts(verStr, true)
	if err != nil {
		return version, err
	}

	if matches["buildName"] != "" {
		version.BuildName = matches["buildName"]
	}

	version.Major, err = util.AtoiUint64(matches["major"])
	if err != nil {
		return version, err
	}

	version.Minor, err = util.AtoiUint64(matches["minor"])
	if err != nil {
		return version, err
	}

	version.Patch, err = util.AtoiUint64(matches["patch"])
	if err != nil {
		return version, err
	}

	version.Release, err = newRelease(matches["release"], matches["releaseSep"],
		matches["releaseNum"])
	if err != nil {
		return version, err
	}

	version.Hash = matches["hash"]

	if matches["additional"] != "" {
		version.Additional, err = util.AtoiUint64(matches["additional"])
		if err != nil {
			return version, err
		}
	}

	if matches["revision"] != "" {
		version.Revision, err = util.AtoiUint64(matches["revision"])
		if err != nil {
			return version, err
		}
	}

	version.Str = verStr

	return version, nil
}

// ParseTarantool parses the version that tarantool --version reports. The SDK
// parser reads it first and its result is converted to Version, so tt and the
// SDK read a Tarantool build the same way. A string the SDK does not read, such
// as a dotted pre-release, is parsed by Parse.
func ParseTarantool(verStr string) (Version, error) {
	parsed, err := sdk.ParseTarantoolVersion(verStr)
	if err != nil {
		return Parse(verStr)
	}

	version := Version{
		Major:      parsed.Major,
		Minor:      parsed.Minor,
		Patch:      parsed.Patch,
		Additional: parsed.Commits,
		Revision:   parsed.Revision,
		Release: Release{
			Type: releaseTypeOfSDK(parsed.Release),
			Num:  parsed.ReleaseNum,
			str:  "",
		},
		Hash:      "",
		Str:       verStr,
		Tarball:   "",
		BuildName: parsed.BuildName,
	}

	if parsed.Release != sdk.ReleaseGA {
		version.Release.str = parsed.Release.String()
		if parsed.ReleaseNum != 0 {
			version.Release.str += strconv.FormatUint(parsed.ReleaseNum, 10)
		}
	}

	if parsed.Hash != "" {
		version.Hash = "g" + parsed.Hash
	}

	return version, nil
}

// releaseTypeOfSDK maps the SDK's release stage to the release type of Version.
func releaseTypeOfSDK(release sdk.ReleaseType) ReleaseType {
	switch release {
	case sdk.ReleaseNightly:
		return TypeNightly
	case sdk.ReleaseAlpha:
		return TypeAlpha
	case sdk.ReleaseBeta:
		return TypeBeta
	case sdk.ReleaseRC:
		return TypeRC
	default:
		return TypeRelease
	}
}

// ParseTt parses a tt version string with format '<major>.<minor>.<patch>.<hash>'
// and return the version value it represents. A build of a pre-release tag
// names it as '<major>.<minor>.<patch>-<pre-release>.<hash>', and the numbers
// come from the version without the pre-release.
func ParseTt(verStr string) (Version, error) {
	verToParse := strings.Trim(verStr, "\n")
	numStr, hashStr, found := strings.CutLast(verToParse, ".")

	if !found {
		return Version{}, newInvalidVersionError(verStr)
	}

	semver, semverErr := goVersion.NewVersion(numStr)
	if semverErr == nil && semver.Prerelease() != "" {
		numStr = semver.Core().String()
	}

	numVersions := strings.Split(numStr, ".")

	if len(numVersions) != semanticVersionParts {
		return Version{}, fmt.Errorf("%w%q does not match <major>.<minor>.<patch> format",
			errVersionDoesNotMatchSemanticFormat, numStr)
	}

	var (
		err       error
		ttVersion Version
	)

	ttVersion.Major, err = util.AtoiUint64(numVersions[0])
	if err != nil {
		return Version{}, err
	}

	ttVersion.Minor, err = util.AtoiUint64(numVersions[1])
	if err != nil {
		return Version{}, err
	}

	ttVersion.Patch, err = util.AtoiUint64(numVersions[2])
	if err != nil {
		return Version{}, err
	}

	isHashValid, err := util.IsValidCommitHash(hashStr)
	if err != nil {
		return Version{}, err
	}

	if !isHashValid {
		return Version{}, fmt.Errorf("%w%q has a wrong format", errHashHasAWrongFormat, hashStr)
	}

	ttVersion.Hash = hashStr
	ttVersion.Str = verToParse

	return ttVersion, nil
}

// VersionSlice attaches the methods of sort.Interface to []Version, sorting from oldest to newest.
type VersionSlice []Version

// Len implements sort.Interface.
func (v VersionSlice) Len() int {
	return len(v)
}

// IsLess returns true if verLeft is less than verRight.
func IsLess(verLeft, verRight Version) bool {
	left := []uint64{
		verLeft.Major, verLeft.Minor,
		verLeft.Patch, uint64(verLeft.Release.Type),
		verLeft.Release.Num, verLeft.Additional, verLeft.Revision,
	}
	right := []uint64{
		verRight.Major, verRight.Minor,
		verRight.Patch, uint64(verRight.Release.Type),
		verRight.Release.Num, verRight.Additional, verRight.Revision,
	}

	largestLen := max(len(left), len(right))

	for idx := range largestLen {
		var valLeft, valRight uint64 = 0, 0

		if idx < len(left) {
			valLeft = left[idx]
		}

		if idx < len(right) {
			valRight = right[idx]
		}

		if valLeft != valRight {
			return valLeft < valRight
		}
	}

	return false
}

// Less implements sort.Interface, sorting from oldest to newest.
func (v VersionSlice) Less(i, j int) bool {
	return IsLess(v[i], v[j])
}

// Swap implements sort.Interface.
func (v VersionSlice) Swap(i, j int) {
	v[i], v[j] = v[j], v[i]
}
