---
title: Adaptive
meta_desc: Provides an overview of the Adaptive Provider for Pulumi.
layout: package
---

The Adaptive provider for Pulumi lets you manage [Adaptive](https://adaptive.live)
infrastructure — resource connections, access endpoints, authorizations, groups,
and scripts — as code, in any Pulumi language.

Adaptive is an access-management platform: it brokers secure, audited,
time-limited access to databases, cloud accounts, Kubernetes clusters, servers,
and other infrastructure. This provider manages that surface declaratively:

- `adaptive.Resource` — a connection to an external service (database, cloud
  account, Kubernetes cluster, …). The `type` field selects the integration;
  around 50 are supported.
- `adaptive.Endpoint` — a secure, time-limited access point to a resource
  (TTL, just-in-time approval, users/groups).
- `adaptive.Authorization` — a permission policy for a resource type.
- `adaptive.Group` — a bundle of users and endpoints.
- `adaptive.Script` — a command attached to an endpoint.
- `adaptive.Schedule` — an auto-approval schedule window for users, groups, and endpoints.
- `adaptive.DataProtection` — a data-masking policy for a resource.
- `adaptive.WorkspaceSettings` — the workspace settings singleton (only fields you set are managed).
- `adaptive.WorkspaceUserRole` — a local role for an existing workspace member; independent of IdP roles.
- `adaptive.SsoSync` — the IdP groups included in SSO sync for an SSO provider.
- `adaptive.ServiceAccountTimeoutOverride` — a timeout override for an existing user or team, on one endpoint or all endpoints.

## Secret management

Read the [secret management guide](./secret-management.md) before importing or
updating credential-bearing integrations. It explains secret config, explicit
clears, held-value safety checks, external rotations, and recovery workflows.

## Example

{{< chooser language "typescript,python,go,csharp" >}}

{{% choosable language typescript %}}

```typescript
import * as adaptive from "@adaptive-scale/pulumi-adaptive";

const db = new adaptive.Resource("my-db", {
    name: "staging-postgres",
    type: "postgres",
    host: "db.example.internal",
    port: "5432",
    username: "adaptive",
    password: "example-password",
    sslMode: "require",
});

const endpoint = new adaptive.Endpoint("my-db-access", {
    name: "staging-db-access",
    resource: db.name,
    ttl: "8h",
    users: ["dev@example.com"],
});
```

{{% /choosable %}}

{{% choosable language python %}}

```python
import pulumi_adaptive as adaptive

adaptive.WorkspaceUserRole("member-role",
    email="member@example.com",
    role="workspaceapprover")

# email must identify an existing workspace member. Local role updates are blocked
# if any enabled workspace IdP owns effective role synchronization, regardless of
# the member's IdP. Disable role sync separately for all such providers first.
# WorkspaceUserRole does not disable sync automatically.

db = adaptive.Resource("my-db",
    name="staging-postgres",
    type="postgres",
    host="db.example.internal",
    port="5432",
    username="adaptive",
    password="example-password",
    ssl_mode="require")

endpoint = adaptive.Endpoint("my-db-access",
    name="staging-db-access",
    resource=db.name,
    ttl="8h",
    users=["dev@example.com"])
```

{{% /choosable %}}

{{% choosable language go %}}

```go
package main

import (
	"github.com/adaptive-scale/pulumi-adaptive/sdk/go/adaptive"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

func main() {
	pulumi.Run(func(ctx *pulumi.Context) error {
		db, err := adaptive.NewResource(ctx, "my-db", &adaptive.ResourceArgs{
			Name:     pulumi.String("staging-postgres"),
			Type:     pulumi.String("postgres"),
			Host:     pulumi.String("db.example.internal"),
			Port:     pulumi.String("5432"),
			Username: pulumi.String("adaptive"),
			Password: pulumi.String("example-password"),
			SslMode:  pulumi.String("require"),
		})
		if err != nil {
			return err
		}

		_, err = adaptive.NewEndpoint(ctx, "my-db-access", &adaptive.EndpointArgs{
			Name:     pulumi.String("staging-db-access"),
			Resource: db.Name,
			Ttl:      pulumi.String("8h"),
			Users:    pulumi.StringArray{pulumi.String("dev@example.com")},
		})
		return err
	})
}
```

{{% /choosable %}}

{{% choosable language csharp %}}

```csharp
using Pulumi;
using Adaptive = AdaptiveScale.Adaptive;

return Deployment.RunAsync(() =>
{
    var db = new Adaptive.Resource("my-db", new Adaptive.ResourceArgs
    {
        Name = "staging-postgres",
        Type = "postgres",
        Host = "db.example.internal",
        Port = "5432",
        Username = "adaptive",
        Password = "example-password",
        SslMode = "require",
    });

    var endpoint = new Adaptive.Endpoint("my-db-access", new Adaptive.EndpointArgs
    {
        Name = "staging-db-access",
        Resource = db.Name,
        Ttl = "8h",
        Users = new[] { "dev@example.com" },
    });
});
```

{{% /choosable %}}

{{< /chooser >}}
