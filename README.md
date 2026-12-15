# Pulumi Provider for Adaptive

[![CI](https://github.com/adaptive-scale/pulumi-adaptive/actions/workflows/ci.yml/badge.svg)](https://github.com/adaptive-scale/pulumi-adaptive/actions/workflows/ci.yml)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)

A native [Pulumi](https://www.pulumi.com/) provider for [Adaptive](https://adaptive.live),
the access-management platform. It lets you manage Adaptive infrastructure —
resource connections, access endpoints, authorizations, groups, and scripts —
as code, the same surface offered by the
[Adaptive Terraform provider](https://registry.terraform.io/providers/adaptive-scale/adaptive),
but for Pulumi.

It is built with [`pulumi-go-provider`](https://github.com/pulumi/pulumi-go-provider)
and talks directly to the Adaptive REST API — there is no dependency on
Terraform or the Terraform bridge.

## Resources

| Pulumi resource | Description |
|---|---|
| `adaptive.Resource` | A connection to an external service (database, cloud, Kubernetes, …). The `type` field selects the integration; every integration type the Adaptive platform registers (~82) is supported. |
| `adaptive.Endpoint` | A secure, time-limited access point to a resource (TTL, JIT approval and modes, users/groups, web-access toggles, output capture). |
| `adaptive.Authorization` | A permission policy for a resource type. |
| `adaptive.Group` | A bundle of users and endpoints, optionally linked to a Slack channel. |
| `adaptive.Script` | A command attached to an endpoint, with optional description and parameter docs. |
| `adaptive.Schedule` | An auto-approval (or auto-reject) schedule window applied to users, groups, and endpoints. |
| `adaptive.DataProtection` | A data-masking policy for a resource (per-database/table/column masking rules). |
| `adaptive.WorkspaceSettings` | Singleton for Organization > Workspace Settings. Only fields set in the program are managed. |
| `adaptive.WorkspaceUserRole` | Manages a local role for an existing workspace member. |
| `adaptive.SsoSync` | Which IdP groups are included in SSO sync for one SSO provider, plus login, auto sync and role sync toggles. |
| `adaptive.ServiceAccountTimeoutOverride` | A timeout override for an existing workspace user or team, scoped to one endpoint or all endpoints. |

Notification/webhook integrations (e.g. MS Teams workflows) are managed through
`adaptive.Resource` with the matching `type` (e.g. `msteams_workflow` + `webhookUrl`).

### Workspace settings and SSO group sync

```python
adaptive.WorkspaceUserRole("member-role",
    email="member@example.com",
    role="workspaceapprover")
```

Supported local roles are `workspaceadmin`, `workspaceuser`, `workspaceauditor`, `workspaceapprover`, `workspaceoperator`, and `workspacesoc`. These local roles are independent of IdP roles. The member must already exist. `email` must identify an existing workspace member. Deleting this resource leaves the member's role unchanged. Email changes replace the resource. Local role updates are blocked whenever any enabled IdP in the workspace owns effective role synchronization, regardless of the member's IdP. Disable role synchronization separately for all such providers before managing local roles. This resource does not disable sync automatically.

```python
adaptive.WorkspaceSettings("workspace",
    mfa_enabled=True,
    timezone="Europe/Stockholm",
    max_jit_request_duration="8h")

adaptive.SsoSync("onelogin-sync",
    provider_id="REPLACE_WITH_EXISTING_SSO_INTEGRATION_ID", # existing OneLogin integration id
    auto_sync_enabled=True,
    groups=["REPLACE_WITH_IDP_GROUP_ID"]) # existing OneLogin group id
```

`WorkspaceSettings` is a singleton: fields you leave unset are never sent and never
diff, and `pulumi destroy` stops managing the settings without resetting them.
`SsoSync` replaces and manages the persisted group selection when `groups` is set.
An explicit `groups=[]` clears the selection and detects later selection drift.
Omitting `groups`, including removing it from the program, leaves the selection
untouched and unmanaged. An empty persisted selection makes auto sync fall back
to its legacy behaviour, not stop syncing users. Destroying the resource clears
the selection and does not delete teams, users or disable login. Requires a backend that exposes the
`/terraform/workspace/settings` and `/terraform/sso-sync` routes.

### Service account timeout overrides

```python
adaptive.ServiceAccountTimeoutOverride("extended-timeout",
    subject_type="team",
    subject_id="EXISTING_TEAM_ID",
    endpoint_id="EXISTING_ENDPOINT_ID",
    timeout="2d",
    reason="Scheduled maintenance")
```

Use `subject_type="user"` with a workspace user ID, or `"team"` with a team ID.
Leave `endpoint_id` unset to apply to all endpoints. Changing the subject or
endpoint scope replaces the override; changing `timeout`, `reason`, or
`expires_at` updates it in place. Timeout accepts Go duration syntax (such as
`90m`) or whole days (`2d`), from `10m` through `365d` inclusive.

Set `expires_at` to a future RFC3339 timestamp, or omit it for no expiry.
Removing it from the program clears the stored expiry. Expired overrides stay
readable and importable; renew or clear a past expiry before updating the row.
Destroy deletes only the managed override, not its subject, endpoint, sibling
overrides, or workspace defaults. If an override already exists for the same
subject and scope, import it by its Adaptive override ID rather than creating
another one.

Requires an Adaptive backend that exposes the service-token CRUD routes under
`/api/v1/terraform/workspace/account/timeout/overrides` and a workspace-admin
service token.

### Data protection (masking)

```typescript
const policy = new adaptive.DataProtection("mask-pii", {
    resource: db.name,
    masks: [{
        databaseName: "shop",
        tables: [{
            tableName: "users",
            schema: "public",
            maskedColumns: [
                { columnName: "email", maskingType: "email" },
                { columnName: "ssn", maskingType: "ssn" },
            ],
        }],
    }],
});

// Serve masked sessions by attaching the generated authorization:
const masked = new adaptive.Endpoint("masked-access", {
    name: "shop-masked",
    resource: db.name,
    authorization: policy.authorizationName,
});
```

Masking types: `name`, `email`, `ssn`, `phone`, `cc`, `aadhar`, `first4`,
`last4`, `redact`, `hash`, and `disable` (omits the column entirely). Caveats:
creating a policy for a resource that already has one (e.g. configured in the
UI) adopts and overwrites it; `pulumi destroy` turns masking **off** (the
platform's documented behavior — there is no hard delete), leaving the
`masked_<resource>` authorization and any already-provisioned masked views in
place; masked views are created lazily when a session starts.

All resources support `pulumi refresh` (drift detection, including out-of-band
deletion) and `pulumi import` (see [Importing existing objects](#importing-existing-objects)).

## Installation

The plugin binary is downloaded automatically from this repo's GitHub releases
(the schema's `pluginDownloadURL` points at
`github://api.github.com/adaptive-scale/pulumi-adaptive`), so nothing needs
installing for the provider itself.

**No SDK is published to a package registry** — not npm, PyPI, or NuGet. Install
from this repository:

```bash
# Go — the sdk/vX.Y.Z tag is what Go modules resolve
go get github.com/adaptive-scale/pulumi-adaptive/sdk@latest

# Python — from the sdk/python subdirectory of a release tag
VERSION=$(make -s print-version)
pip install "pulumi_adaptive @ git+https://github.com/adaptive-scale/pulumi-adaptive.git@v$VERSION#subdirectory=sdk/python"
```

Node.js and .NET have no published package, so build them from source and install
from the local path:

```bash
make build_nodejs   # -> sdk/nodejs/bin, then: npm install <path-to>/sdk/nodejs/bin
make build_dotnet   # -> a .nupkg under sdk/dotnet/bin, usable as a local NuGet source
```

For local development of the provider itself, `make install` puts the plugin on
your `PATH` at the version in the Makefile; Pulumi prefers it over a downloaded
one and says so in a warning.

## Configuration

Generate a service account token in the Adaptive console, then set it in the
environment:

```bash
export ADAPTIVE_SVC_TOKEN="your-service-token"
export ADAPTIVE_URL="https://your-workspace"   # optional
```

| Env var | Default |
|---|---|
| `ADAPTIVE_SVC_TOKEN` | falls back to `~/.adaptive/token` |
| `ADAPTIVE_URL` | `https://app.adaptive.live` |

`ADAPTIVE_SVC_TOKEN` may hold a raw token or the JSON that `adaptive login`
writes, in either the `{token,url}` or `{deployments:{...}}` shape; a
multi-deployment config without a `default` is refused rather than guessed at.

The provider takes no Pulumi config: the environment is the only way in, so
credentials never reach stack state. One process therefore targets one workspace.
See [Installation & configuration](docs/installation-configuration.md) for the
reasoning and for upgrading from a version that had config.

## Usage

```typescript
import * as adaptive from "@adaptive-scale/pulumi-adaptive";

// A connection to a Postgres database.
const db = new adaptive.Resource("my-db", {
    name: "playground-postgres",
    type: "postgres",
    host: "db.example.com",
    port: "5432",
    username: "admin",
    password: "not-a-real-password",
    sslMode: "require",
});

// A time-limited access endpoint to it.
const endpoint = new adaptive.Endpoint("my-db-access", {
    name: "playground-db-access",
    resource: db.name,
    ttl: "8h",
    users: ["you@example.com"],
});
```

The same program — plus an authorization and a group — lives in each language
under [`examples/`](examples): [`go`](examples/go), [`nodejs`](examples/nodejs),
[`python`](examples/python). Run one with:

```bash
export ADAPTIVE_SVC_TOKEN="your-service-token"
export ADAPTIVE_URL="https://app.adaptive.live"   # or your workspace
pulumi stack init dev
pulumi up
```

> **Authorization permissions:** for SQL resource types (postgres, mysql,
> sqlserver, …) and kubernetes, `permissions` must be structured YAML — a bare
> value like `"SELECT"` is rejected by the API. See `examples/go/main.go`.

## Google Workspace SSO

Use `adaptive.Resource` with `type: "google"`. In Python, the optional directory
API inputs are `service_account` and `admin_email`; in TypeScript/JavaScript they
are `serviceAccount` and `adminEmail` (Go: `ServiceAccount` and `AdminEmail`).
These map to the backend configuration keys `serviceAccount` and `adminEmail`.

`service_account` takes the **JSON credentials document as a string**, not a file
path or service account email. It is marked secret in the schema. Both inputs
are optional so existing OAuth-only configurations continue to work.

```python
cfg = pulumi.Config()
google = adaptive.Resource("google-sso",
    name="google-sso",
    type="google",
    domain="https://accounts.google.com",
    client_id=cfg.require("googleClientId"),
    client_secret=cfg.require_secret("googleClientSecret"),
    service_account=cfg.require_secret("googleServiceAccount"),
    admin_email="admin@example.com")
```

The `serviceAccount` input is shared with other integration types, so it is
secret-typed for all of them; its wire key and meaning remain integration-specific.

## Secrets

See the [secret management guide](docs/secret-management.md) for the input-intent
matrix, deployment and rotation workflows, imports, recovery, and detection limits.

Credential-bearing fields (`password`, `secretAccessKey`, `clientSecret`, SSH
keys, API tokens, webhook URLs, connection-string `uri`s, script `command`s, …)
are marked secret in the provider schema. The engine therefore shows them as
`[secret]` in `pulumi preview`/`up` output and encrypts them in the stack
state — **even when the program passes a plaintext literal**, in every
language.

To keep secrets out of source code, put them in stack config:

```bash
pulumi config set --secret dbPassword
```

```python
cfg = pulumi.Config()
db = adaptive.Resource("db",
    name="prod-postgres", type="postgres",
    host="...", username="app",
    password=cfg.require_secret("dbPassword"))
```

Optional resource string inputs distinguish omission from an explicit empty
string. If Adaptive reports an empty value, refresh keeps an omitted input
omitted and an explicitly empty input empty. For example, a Snowflake resource
with `password=""` does not continually re-add that empty password after refresh.
A previously nonempty value cleared in Adaptive is still reconciled as cleared;
this does not suppress actual secret drift or bypass held-value update guards.

**Resource secret drift detection.** Ordinary Adaptive resource reads withhold
recognized secret values and can return an opaque server-side fingerprint per
reported secret. The Resource provider records fingerprints in `appliedDigests`
after writes and compares them on `pulumi refresh`, so a covered out-of-band
rotation shows up in the next preview on its argument — as `[secret]`, not the
credential. Script bodies use a separate `commandDigest` algorithm; see the guide
before generalizing these Resource guarantees.

What the preview then does depends on your program, because the platform stores
the configuration as a single blob and every update replaces it whole:

- the argument is in your program — the update re-applies your value.
- it is not — preview shows removal, but the update-time guard requires you to
  supply the held value or explicitly set the argument to `""` before clearing it.
  Omitting a credential is not permission to delete it during an unrelated update.

A secret *added* out-of-band is reported the same way. Notes:

- Requires an Adaptive backend with digest support; against older servers,
  refresh keeps the prior value silently (previous behavior).
- A missing baseline on import or legacy state is initialized from a complete
  server observation. A known-empty baseline is retained, so the first secret
  added later is detected too. An explicitly empty argument contradicts a held
  secret even without a historical baseline; refresh reports that conflict rather
  than accepting it, including when an earlier provider already seeded it.
- Failed or incomplete fingerprint captures retain the previous baseline (or
  leave a new resource's baseline unknown). Missing digest metadata alone is not
  proof that no secrets exist.
- Fingerprints are keyed comparison metadata scoped to the server's context.
  Rotating the fingerprint key can resemble widespread credential drift;
  investigate the backend change before approving unexpected rewrites.
- `pulumi import` cannot recover secret values: set them in config, and the
  first `pulumi up` re-establishes them; drift detection is active from then on.
- A secret nested inside a structured field (the `adaptive_rdp` target list) is
  reported as a warning naming the field rather than as a preview diff — there
  is no single argument to attach it to.

## Importing existing objects

Every resource type imports by its Adaptive object ID:

```bash
pulumi import adaptive:index:Resource     my-db      <resource-id>
pulumi import adaptive:index:Endpoint     my-access  <endpoint-id>
pulumi import adaptive:index:Authorization my-auth   <authorization-id>
pulumi import adaptive:index:Group        my-group   <group-id>
pulumi import adaptive:index:Script       my-script  <script-id>
pulumi import adaptive:index:Schedule     my-window  <schedule-id>
pulumi import adaptive:index:DataProtection my-policy <resource-id>
pulumi import adaptive:index:ServiceAccountTimeoutOverride extended-timeout <override-id>
```

(`DataProtection` imports by the protected **resource's** ID — a policy has no
separate identity of its own.)

Before updating an imported integration with held credentials, obtain the values
you intend to retain from an authorized secret source and supply them using secret
config, or explicitly clear them. A privileged secret export is a separate
sensitive operation, not a routine import prerequisite. See the
[import workflow](docs/secret-management.md#importing-an-existing-integration).

Some values are write-only in ordinary Adaptive API reads, so the provider
cannot recover them during import:

- **Script `command`**: script bodies are never returned by the API. After
  importing a script, set `command` in your program; the first `pulumi up`
  rewrites it; refresh cannot recover the withheld body.
- **Resource secrets**: recognized passwords, keys, and tokens are stripped from
  ordinary reads. Supply the matching public arguments from an authorized secret
  source, or explicitly clear them. The import warning names those arguments;
  resupplying them can produce a one-time `+` diff. An unrelated update that omits
  recognized held credentials is rejected, even after a clean import preview.
- **Webhook URLs** (e.g. `msteams_workflow` resources): redacted like other secrets.
- **Schedules are upserted by name**: creating a schedule whose name already
  exists on the backend adopts the existing schedule instead of failing.

Refresh behavior: optional inputs you never set are not overwritten with
server-computed defaults (memory/cpu/cluster/idle timeout), so refresh stays
clean; out-of-band deletion drops the resource from state; against Adaptive
servers older than the accompanying backend change, refreshing a deleted
endpoint/authorization fails loudly instead of pruning it.

The protection against clearing a server-held value runs in `Update`, so an
omitted argument is rejected at apply time rather than preview time. `Check`
does not receive prior state or its fingerprints. The existing read-side drift
check therefore covers `refresh` and `up --refresh` only. Every resource update
requires a successful preflight read with identity, integration type, readable
configuration, and evidence accounting for previously held secrets. Failed,
not-found, or detectably incomplete reads block the write; restore read access
and a complete response, then refresh and retry. Older servers may supply
`redactedKeys` without fingerprints. The API has no completeness token: a
previously unknown secret silently omitted from an otherwise valid response
cannot be distinguished from absence. Post-write fingerprint capture remains
best-effort and does not adopt preflight fingerprints as a write baseline.

## Development

### Repository layout

```
provider/            The provider plugin (its own Go module)
  *.go                client, resources, integration config builders
  cmd/
    pulumi-resource-adaptive/   the plugin binary
    gen/                        in-process schema + SDK generator (no Pulumi CLI needed)
sdk/                 The generated SDKs (go/ is its own Go module; nodejs/, python/, dotnet/)
schema.json          The generated Pulumi schema
docs/                Pulumi Registry docs (_index.md, installation-configuration.md)
examples/            Example Pulumi programs (go/, nodejs/, python/)
Makefile             build / gen / install helpers
.goreleaser.yml      Plugin binary release configuration
```

### Building

```bash
make build       # compile the provider plugin into provider/bin/
make gen         # regenerate schema.json and the Go/Node.js/Python SDKs
make gen_dotnet  # regenerate the .NET SDK (requires the Pulumi CLI)
make build_sdks  # build every language SDK
make test        # sanity-check that everything compiles
```

The schema and the Go/Node.js/Python SDKs are generated **in-process** by
`provider/cmd/gen` using `pulumi/pkg` codegen, so generation does not require
the Pulumi CLI. The .NET SDK goes through `pulumi package gen-sdk` because its
codegen lives outside `pulumi/pkg`.

To develop against an unreleased provider, install the plugin onto your `PATH`
where Pulumi discovers it as an ambient plugin:

```bash
make install    # builds pulumi-resource-adaptive into $(go env GOPATH)/bin
```

### Releasing

Push a `vX.Y.Z` tag. The release workflow then:

1. builds the plugin binaries for every OS/arch with GoReleaser and attaches
   them to a GitHub release (`pulumi-resource-adaptive-vX.Y.Z-<os>-<arch>.tar.gz`) —
   this is what `pluginDownloadURL` resolves against,
2. regenerates the SDKs at the release version and uploads them as workflow
   artifacts,
3. tags `sdk/vX.Y.Z` so `go get` resolves the Go SDK.

No SDK is published to a package registry, so no publishing secrets are needed.

## Status

Early/experimental. The provider compiles, emits a valid schema, and the
generated SDKs (Go, TypeScript, Python, .NET) build; the Go SDK is exercised
end-to-end by the integration tests (see `examples/go` and `tests/integration`).

### JIT approver groups

Set `jitApproverGroups: ["Database on-call"]` on an endpoint to select existing
workspace groups by name, alongside `jitApprovers` (individual email addresses).
Members must have enabled accounts and the approver or admin role. Groups do not
grant endpoint access; overlapping members count once toward the existing quorum.

Omit `jitApproverGroups` to leave externally configured groups unmanaged. An
explicit empty list clears only groups. Refresh preserves unmanaged fields and
import adopts the server's group selection. If groups are managed, refresh fails
when the server omits the group field, rather than recording an empty selection.
User-only programs still refresh against older servers. The provider rejects unsupported
servers before mutation. Deploy group-aware API and worker versions and enable
`JIT_APPROVER_GROUPS_ENABLED=true` before setting groups. Group-only changes do not
restart endpoints.
