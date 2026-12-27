package app

import (
	"crypto/fips140"
	"fmt"
	"runtime/debug"
)

// goFIPS140 returns the GOFIPS140 build setting, which uniquely identifies the frozen Go Cryptographic Module the
// provisioner was built with.
func goFIPS140() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			if s.Key == "GOFIPS140" {
				return s.Value
			}
		}
	}
	return "not set"
}

// goModuleCMVP maps Go Cryptographic Modules, by their GOFIPS140 build setting, to their CMVP certificates (see
// https://go.dev/doc/security/fips140). It's keyed by the build setting rather than fips140.Version() as only some
// iterations of a version are certified, e.g. v1.26.0 only from Go 1.26.12. The binary can't know these: they are
// assigned by NIST after the module is frozen, so keep this in sync with GOFIPS140 in buildscripts/build.sh.
var goModuleCMVP = map[string]string{
	"v1.0.0-c2097c7c":  "#5247",
	"v1.26.0-cd900eea": "#5581",
}

// cmvp returns the CMVP certificate of the Go Cryptographic Module the provisioner was built with.
func cmvp() string {
	if c, ok := goModuleCMVP[goFIPS140()]; ok {
		return c
	}
	return "none known"
}

// checkFIPS returns an error if the provisioner's Go FIPS 140-3 mode isn't the one requested by --supports-fips. The
// mode can't be changed at runtime: it's set on startup by GODEBUG=fips140.
func checkFIPS(enable bool) error {
	if fips140.Enabled() == enable {
		return nil
	}
	if enable {
		return fmt.Errorf("--supports-fips=true, but the provisioner isn't in FIPS 140-3 mode: set GODEBUG=fips140=on")
	}
	return fmt.Errorf("--supports-fips=false, but the provisioner is in FIPS 140-3 mode: set GODEBUG=fips140=off")
}

// printFIPS prints the Go FIPS 140-3 mode, and the Go Cryptographic Module the provisioner was built with.
func printFIPS() {
	fmt.Printf("FIPS 140-3 mode:         %t\n", fips140.Enabled())
	fmt.Printf("FIPS 140-3 enforced:     %t\n", fips140.Enforced())
	fmt.Printf("Go Cryptographic Module: %s (GOFIPS140=%s)\n", fips140.Version(), goFIPS140())
	fmt.Printf("CMVP certificate:        %s\n", cmvp())
}
