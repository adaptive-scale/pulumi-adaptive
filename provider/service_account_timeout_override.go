package adaptive

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	p "github.com/pulumi/pulumi-go-provider"
	"github.com/pulumi/pulumi-go-provider/infer"
)

// ServiceAccountTimeoutOverride manages one timeout exception in an existing workspace.
type ServiceAccountTimeoutOverride struct{}

type ServiceAccountTimeoutOverrideArgs struct {
	SubjectType string  `pulumi:"subjectType" provider:"replaceOnChanges"`
	SubjectId   string  `pulumi:"subjectId" provider:"replaceOnChanges"`
	EndpointId  *string `pulumi:"endpointId,optional" provider:"replaceOnChanges"`
	Timeout     string  `pulumi:"timeout"`
	ExpiresAt   *string `pulumi:"expiresAt,optional"`
	Reason      string  `pulumi:"reason"`
}

type ServiceAccountTimeoutOverrideState struct {
	ServiceAccountTimeoutOverrideArgs
}

const overrideToken = "adaptive:index:ServiceAccountTimeoutOverride"

// The pinned infer library can turn a secret unknown into a known placeholder
// when applying secrets after Check. Unknown scalar inputs are never normalized,
// so return their original values (and metadata) after successful validation.
func preserveOverrideUnknowns(check func(context.Context, p.CheckRequest) (p.CheckResponse, error)) func(context.Context, p.CheckRequest) (p.CheckResponse, error) {
	return func(ctx context.Context, req p.CheckRequest) (p.CheckResponse, error) {
		resp, err := check(ctx, req)
		if err != nil || len(resp.Failures) != 0 || string(req.Urn.Type()) != overrideToken {
			return resp, err
		}
		for _, key := range []string{"subjectType", "subjectId", "endpointId", "timeout", "expiresAt", "reason"} {
			if v := req.Inputs.Get(key); v.IsComputed() {
				resp.Inputs = resp.Inputs.Set(key, v)
			}
		}
		return resp, nil
	}
}

func (r *ServiceAccountTimeoutOverride) Annotate(a infer.Annotator) {
	a.Describe(r, "Manages a single service account timeout override. Import by the Adaptive override ID. A conflicting override is not automatically adopted.")
}

func (a *ServiceAccountTimeoutOverrideArgs) Annotate(n infer.Annotator) {
	n.Describe(&a.SubjectType, "The kind of existing subject: user or team. Changing it replaces the override.")
	n.Describe(&a.SubjectId, "ID of an existing workspace user or team. Changing it replaces the override.")
	n.Describe(&a.EndpointId, "ID of an existing endpoint. Omitted or blank applies to all endpoints. Changing scope replaces the override.")
	n.Describe(&a.Timeout, "Timeout from 10m through 365d, expressed as a Go duration or whole days (for example, 90m or 2d).")
	n.Describe(&a.ExpiresAt, "Optional RFC3339 expiry. Omit it to clear the expiry. Adaptive requires a future expiry when writing, but expired overrides can still be read and imported.")
	n.Describe(&a.Reason, "Required reason for the override.")
}

func validOverrideTimeout(value string) bool {
	if days, ok := strings.CutSuffix(value, "d"); ok {
		n, err := strconv.Atoi(days)
		return err == nil && n >= 1 && n <= 365
	}
	d, err := time.ParseDuration(value)
	return err == nil && d >= 10*time.Minute && d <= 365*24*time.Hour
}

func (*ServiceAccountTimeoutOverride) Check(ctx context.Context, req infer.CheckRequest) (infer.CheckResponse[ServiceAccountTimeoutOverrideArgs], error) {
	a, failures, err := infer.DefaultCheck[ServiceAccountTimeoutOverrideArgs](ctx, req.NewInputs)
	out := infer.CheckResponse[ServiceAccountTimeoutOverrideArgs]{Inputs: a, Failures: failures}
	if err != nil || len(failures) != 0 {
		return out, err
	}
	known := func(key string) bool { return !req.NewInputs.Get(key).HasComputed() }
	fail := func(key, reason string) {
		out.Failures = append(out.Failures, p.CheckFailure{Property: key, Reason: reason})
	}
	if known("subjectType") && a.SubjectType != "user" && a.SubjectType != "team" {
		fail("subjectType", "must be user or team")
	}
	if known("subjectId") {
		a.SubjectId = strings.TrimSpace(a.SubjectId)
		if a.SubjectId == "" {
			fail("subjectId", "must not be blank")
		}
	}
	if known("endpointId") {
		a.EndpointId = strPtrOrNil(strings.TrimSpace(sv(a.EndpointId)))
	}
	if known("timeout") {
		a.Timeout = strings.TrimSpace(a.Timeout)
		if !validOverrideTimeout(a.Timeout) {
			fail("timeout", "must be a Go duration or whole days between 10m and 365d")
		}
	}
	if known("reason") {
		a.Reason = strings.TrimSpace(a.Reason)
		if a.Reason == "" {
			fail("reason", "must not be blank")
		}
	}
	if known("expiresAt") && a.ExpiresAt != nil {
		expiry, err := time.Parse(time.RFC3339, *a.ExpiresAt)
		if err != nil {
			fail("expiresAt", "must be an RFC3339 timestamp; omit it to clear the expiry")
		} else {
			a.ExpiresAt = strPtrOrNil(formatOverrideExpiry(expiry))
		}
	}
	out.Inputs = a
	return out, nil
}

func (a ServiceAccountTimeoutOverrideArgs) request() timeoutOverrideRequest {
	return timeoutOverrideRequest{SubjectType: a.SubjectType, SubjectID: a.SubjectId, EndpointID: sv(a.EndpointId), Timeout: a.Timeout, ExpiresAt: a.ExpiresAt, Reason: a.Reason}
}

func (a ServiceAccountTimeoutOverrideArgs) sameTarget(b ServiceAccountTimeoutOverrideArgs) bool {
	return a.SubjectType == b.SubjectType && a.SubjectId == b.SubjectId && sv(a.EndpointId) == sv(b.EndpointId)
}

func (*ServiceAccountTimeoutOverride) Create(ctx context.Context, req infer.CreateRequest[ServiceAccountTimeoutOverrideArgs]) (infer.CreateResponse[ServiceAccountTimeoutOverrideState], error) {
	out := infer.CreateResponse[ServiceAccountTimeoutOverrideState]{Output: ServiceAccountTimeoutOverrideState{req.Inputs}}
	if req.DryRun {
		return out, nil
	}
	c, err := clientFromConfig(ctx)
	if err != nil {
		return out, err
	}
	row, err := c.timeoutOverride(ctx, "POST", "", req.Inputs.request())
	if err != nil {
		return out, err
	}
	state := row.state()
	if !req.Inputs.sameTarget(state.ServiceAccountTimeoutOverrideArgs) {
		return out, fmt.Errorf("created timeout override %q returned an unexpected subject or endpoint", row.ID)
	}
	out.ID, out.Output = row.ID, state
	return out, nil
}

func (*ServiceAccountTimeoutOverride) Update(ctx context.Context, req infer.UpdateRequest[ServiceAccountTimeoutOverrideArgs, ServiceAccountTimeoutOverrideState]) (infer.UpdateResponse[ServiceAccountTimeoutOverrideState], error) {
	out := infer.UpdateResponse[ServiceAccountTimeoutOverrideState]{Output: ServiceAccountTimeoutOverrideState{req.Inputs}}
	if req.DryRun {
		return out, nil
	}
	if !req.Inputs.sameTarget(req.State.ServiceAccountTimeoutOverrideArgs) {
		return out, fmt.Errorf("changing a timeout override's subject or endpoint requires replacement")
	}
	c, err := clientFromConfig(ctx)
	if err != nil {
		return out, err
	}
	row, err := c.timeoutOverride(ctx, "PUT", req.ID, req.Inputs.request())
	if err != nil {
		return out, err
	}
	out.Output = row.state()
	if !req.Inputs.sameTarget(out.Output.ServiceAccountTimeoutOverrideArgs) {
		return out, fmt.Errorf("updated timeout override %q returned an unexpected subject or endpoint", req.ID)
	}
	return out, nil
}

func (*ServiceAccountTimeoutOverride) Read(ctx context.Context, req infer.ReadRequest[ServiceAccountTimeoutOverrideArgs, ServiceAccountTimeoutOverrideState]) (infer.ReadResponse[ServiceAccountTimeoutOverrideArgs, ServiceAccountTimeoutOverrideState], error) {
	type response = infer.ReadResponse[ServiceAccountTimeoutOverrideArgs, ServiceAccountTimeoutOverrideState]
	c, err := clientFromConfig(ctx)
	if err != nil {
		return response{}, err
	}
	row, err := c.timeoutOverride(ctx, "GET", req.ID, nil)
	if err != nil {
		return response{}, err
	}
	if row == nil {
		if req.Inputs.SubjectId == "" && req.State.SubjectId == "" {
			return response{}, notFoundOnImport("service account timeout override", req.ID)
		}
		return response{}, nil
	}
	state := row.state()
	return response{ID: row.ID, Inputs: state.ServiceAccountTimeoutOverrideArgs, State: state}, nil
}

func (*ServiceAccountTimeoutOverride) Delete(ctx context.Context, req infer.DeleteRequest[ServiceAccountTimeoutOverrideState]) (infer.DeleteResponse, error) {
	c, err := clientFromConfig(ctx)
	if err != nil {
		return infer.DeleteResponse{}, err
	}
	_, err = c.timeoutOverride(ctx, "DELETE", req.ID, nil)
	return infer.DeleteResponse{}, err
}
