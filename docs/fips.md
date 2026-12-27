# FIPS 140-3

The OpenEBS Dynamic LocalPV Provisioner (LocalPV-Hostpath) image, `docker.io/openebs/provisioner-localpv`, can run in
FIPS 140-3 mode, with its cryptography from CMVP-validated modules. It's off by default in the Helm chart, as in
previous releases.

FIPS 140-3 mode is available from the Dynamic LocalPV Provisioner **v4.7.0**: images of earlier versions don't support
it.

> [!IMPORTANT]
> OpenEBS doesn't run any FIPS 140-3 validation itself, and the Dynamic LocalPV Provisioner isn't a validated module. We
> only aim to use FIPS approved algorithms, from modules validated by their vendors (CMVP certificates) where possible.
>
> Of the images the Dynamic LocalPV Provisioner's Helm chart deploys, the only one the OpenEBS Dynamic LocalPV
> Provisioner project builds for FIPS is its provisioner image, `docker.io/openebs/provisioner-localpv` (see
> [Images](#images)). The helper pod image, `docker.io/openebs/linux-utils`, will also be built for FIPS, but isn't
> yet: until then, its FIPS compliance is the responsibility of you/your organization.

The provisioner's cryptography comes only from the Go Cryptographic Module: it doesn't rely on OpenSSL. OpenSSL is in
the image only as a dependency of some tools, and is configured for FIPS for completeness and future-proofing.

> [!NOTE]
> UBI 9 has no 32-bit ARM image, so the `linux/arm/v7` image is based on Alpine instead: it has no FIPS-only OpenSSL,
> validated OpenSSL FIPS provider or `openssl-fips-test`, and isn't checked by the CI's FIPS and OpenShift checks. Its
> provisioner is built with the Go Cryptographic Module too, but FIPS 140-3 mode is only supported on `linux/amd64`,
> `linux/arm64` and `linux/ppc64le`.

## Images

The images the Dynamic LocalPV Provisioner's Helm chart deploys, from their default registries:

| Image | Runs in | Built by | FIPS 140-3 mode |
|---|---|---|---|
| `docker.io/openebs/provisioner-localpv` | provisioner Deployment, or node DaemonSet with `localpv.nodeDeployment.enabled` | OpenEBS Dynamic LocalPV Provisioner | yes, with `security.fips.enabled` |
| `docker.io/openebs/linux-utils` (`helperPod.image`) | helper pods the provisioner launches to create and delete volume directories, and set their quotas, only when `localpv.nodeDeployment.enabled` isn't set: the node DaemonSet does that itself | OpenEBS linux-utils | no |

## Cryptographic modules

| Module | Used by | Version | CMVP certificate |
|---|---|---|---|
| Go Cryptographic Module | `provisioner-localpv` | `v1.0.0` (`GOFIPS140=v1.0.0-c2097c7c`) | [#5247](https://csrc.nist.gov/projects/cryptographic-module-validation-program/certificate/5247) |
| Red Hat Enterprise Linux 9 - OpenSSL FIPS Provider | OpenSSL in the image, not used by `provisioner-localpv` | `3.0.7-395c1a240fbfffd8` (`openssl-fips-provider-3.0.7-8.el9`) | [#5573](https://csrc.nist.gov/projects/cryptographic-module-validation-program/certificate/5573) |

- **provisioner-localpv** is a static Go binary built with `GOFIPS140=v1.0.0`, so all its cryptography comes from the
  frozen, validated Go Cryptographic Module. It never loads OpenSSL. Its only TLS connections are to the Kubernetes API
  server, and to Google Analytics when `analytics.enabled` is set. Its health probe server is plain HTTP.
- **OpenSSL** isn't used for any of the provisioner's cryptography: it's only pulled in as a dependency of image tools,
  and set up for FIPS in case anything in the image uses it, now or in the future. The image is based on Red Hat UBI 9
  (ubi-micro). Its default OpenSSL config, `/etc/pki/tls/openssl.cnf`, only loads the FIPS (and base) providers, so
  non-approved algorithms can't be used even when asked for explicitly. The stock config is kept as
  `/etc/pki/tls/openssl-no-fips.cnf`.
  - The image installs the validated provider build: UBI 9's repos currently only list
    `openssl-fips-provider-3.0.7-11.el9_8` (module `3.0.7-cda111b5812c30d4`), which was rebuilt to fix CVE-2026-31790
    and submitted to NIST, but isn't validated yet. The validated build doesn't have that fix (rated Moderate by Red
    Hat).
  - Only the `openssl` CLI and the quota tools link OpenSSL. The quota tools (`setquota`, `repquota`, ...) only do so
    through libtirpc's Kerberos support, for quotas of remote (NFS) filesystems, while the provisioner only sets quotas
    of local filesystems, in its node deployment mode.

A module version doesn't contain its CMVP certificate number: NIST assigns it after the module is frozen, and it can
change (#5573 was formerly #4857). The numbers above, and those reported by the tools below, are maintained by hand
from [NIST's CMVP](https://csrc.nist.gov/projects/cryptographic-module-validation-program), [Go's FIPS 140-3
page](https://go.dev/doc/security/fips140) and [Red Hat's FIPS compliance page](https://access.redhat.com/compliance/fips).

## Enabling FIPS mode

Set it in the Helm chart:

```console
helm install openebs-localpv openebs-localpv/localpv-provisioner -n openebs --create-namespace \
  --set security.fips.enabled=true
```

| Value | Default | Effect |
|---|---|---|
| `security.fips.enabled` | `false` | `true`: `GODEBUG=fips140=on`, `OPENSSL_CONF=/etc/pki/tls/openssl.cnf` (FIPS-only) and `--supports-fips=true`. `false`: `GODEBUG=fips140=off` and `OPENSSL_CONF=/etc/pki/tls/openssl-no-fips.cnf` (stock). |
| `security.fips.enforced` | `false` | With `enabled`, `GODEBUG=fips140=only` instead of `on` (see below). No effect without `enabled`. |
| `global.security.fips.enabled`, `global.security.fips.enforced` | unset | Take precedence over the above when set, e.g. by an umbrella chart. |

These are set on the provisioner container, of both the Deployment and the node deployment DaemonSet. Without the
chart, e.g. with the manifests in [deploy/kubectl](../deploy/kubectl), the image itself defaults to FIPS mode:
`fips140=on` is the binary's default, and `openssl.cnf` is FIPS-only.

`--supports-fips=true` makes the provisioner check its FIPS mode on startup, and exit with an error if it isn't in FIPS
mode (e.g. if `GODEBUG` was overridden). Images older than v4.7.0 don't know the flag, so they fail to start rather
than silently running without FIPS mode: e.g. when the chart's `localpv.image.tag` is pinned to an older version.
`--supports-fips=false` likewise checks that the provisioner isn't in FIPS mode. Without the flag, the FIPS mode isn't
checked, which is what the chart does when FIPS mode is off, so the chart still works with older images then.

In FIPS mode, the provisioner's TLS connections only negotiate FIPS-approved protocol versions, cipher suites, key
exchanges and signature algorithms. A Kubernetes API server that doesn't offer any of them can't be reached.

### Go FIPS modes

`GOFIPS140` is fixed at build time: the binary always contains the validated module's code. `GODEBUG=fips140`, set at
startup, decides whether it operates in FIPS mode:

| | `off` | `on` | `only` |
|---|---|---|---|
| Chart | default | `security.fips.enabled` | `security.fips.enabled` + `security.fips.enforced` |
| Module integrity self-check at startup | no | yes, the provisioner aborts on failure | yes |
| Algorithm self-tests, and consistency tests of generated keys | no | yes, the provisioner aborts on failure | yes |
| Random numbers and keys | from the OS | from the module's SP 800-90A DRBG | from the DRBG |
| TLS limited to FIPS-approved settings | no | yes | yes |
| Direct use of non-approved algorithms (e.g. MD5, X25519, DES) | allowed | allowed | error or panic |
| FIPS 140-3 mode active | no | yes | yes |

- **`off`** runs the same algorithm code, but none of what the module's Security Policy requires: no integrity check,
  no self-tests, a non-validated random source, and possibly non-approved TLS settings.
- **`on`** is FIPS mode. Non-approved algorithms can still be called directly, which FIPS 140-3 allows for
  non-security purposes.
- **`only`** additionally fails any use of a non-approved algorithm. Go describes it as "a best effort mode meant for
  testing, assessment, and debugging. It is not intended to be used in production". The CI tests run the provisioner
  with it, to catch any non-approved crypto on the code paths they exercise.

See [Go's FIPS 140-3 documentation](https://go.dev/doc/security/fips140) for details.

### Hosts in FIPS mode

Go's FIPS mode is set only by `GODEBUG=fips140`: Go doesn't follow the host's FIPS mode
(`/proc/sys/crypto/fips_enabled`). RHEL's OpenSSL does: it switches to FIPS mode when the kernel is in FIPS mode,
whatever its config.

So on a FIPS-mode host, set `security.fips.enabled=true`: otherwise the provisioner runs with `fips140=off`, as the
host's FIPS mode doesn't apply to it. Only OpenSSL in the image, which the provisioner's cryptography doesn't rely on,
is in FIPS mode anyway, despite the stock config.

## Where cryptography is used

| Connection | Encryption |
|---|---|
| provisioner-localpv to the Kubernetes API server | TLS, from the Go Cryptographic Module |
| Analytics to Google Analytics, when `analytics.enabled` | TLS, from the Go Cryptographic Module |
| Health probe server (`/healthz`, `/readyz`) | none: plaintext HTTP |

So only the TLS connections use cryptography, which FIPS mode limits to FIPS-approved settings. Without
`localpv.nodeDeployment.enabled`, the provisioner creates and deletes volume directories through helper pods, which it
manages via the Kubernetes API server: it doesn't connect to them. The health probe server isn't encrypted, whether in
FIPS mode or not.

## Checking FIPS mode

The provisioner logs its FIPS mode and Go Cryptographic Module on startup:

```
"FIPS 140-3" mode=true enforced=false goCryptographicModule="v1.0.0" GOFIPS140="v1.0.0-c2097c7c" cmvpCertificate="#5247"
```

The same is printed by `provisioner-localpv --fips-info`, e.g. in a running pod:

```console
$ kubectl exec -n openebs <provisioner-pod> -- provisioner-localpv --fips-info
FIPS 140-3 mode:         true
FIPS 140-3 enforced:     false
Go Cryptographic Module: v1.0.0 (GOFIPS140=v1.0.0-c2097c7c)
CMVP certificate:        #5247
```

For OpenSSL, the image ships Chainguard's [openssl-fips-test](https://github.com/chainguard-sandbox/openssl-fips-test),
which checks that the FIPS provider is available, used by default and blocks non-approved algorithms, and reports the
provider's version and certificate:

```console
$ kubectl exec -n openebs <provisioner-pod> -- openssl-fips-test
...
FIPS cryptographic module provider details (fips.so):
	name:     	Red Hat Enterprise Linux 9 - OpenSSL FIPS Provider
	version:  	3.0.7-395c1a240fbfffd8
	build:    	3.0.7-395c1a240fbfffd8

Locate applicable certificate(s) at: CMVP #5573
```

It uses the OpenSSL config the pod runs with, so it only passes with `security.fips.enabled=true`, or on a FIPS-mode
host.

### Image checks

CI runs [linux-utils' fips-check](https://github.com/openebs/linux-utils#fips-check) on the image, also available
locally with `make fips-check`:

- Red Hat's OpenShift FIPS scanner, [check-payload](https://github.com/openshift/check-payload), checks every
  executable uses a certified module.
- `openssl-fips-test` checks OpenSSL's FIPS mode.
- The provisioner's Go build info must record a Go Cryptographic Module of at least `v1.0.0`.

None of these tools check the exact module build: e.g. check-payload accepts any `openssl-fips-provider` from 3.0.7,
including builds that aren't validated.

## Updating the modules

When moving to a new module, update its pin, and its certificate everywhere it's reported:

- **Go:** `GOFIPS140` in [build.sh](../buildscripts/build.sh), and `goModuleCMVP` in
  [fips.go](../cmd/provisioner-localpv/app/fips.go), keyed by the `GOFIPS140` build setting (`go version -m`), as only
  some builds of a module version are certified: e.g. `v1.26.0`
  ([#5581](https://csrc.nist.gov/projects/cryptographic-module-validation-program/certificate/5581)) only from Go
  1.26.12.
- **OpenSSL:** the `openssl-fips-provider` packages in both [Dockerfile](../buildscripts/provisioner-localpv/Dockerfile)
  and [provisioner-localpv.Dockerfile](../buildscripts/provisioner-localpv/provisioner-localpv.Dockerfile), and
  linux-utils' `openssl-fips-test-rhel.patch`, which adds the certificate to `openssl-fips-test`.
- This document.
