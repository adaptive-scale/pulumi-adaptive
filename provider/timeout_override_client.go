package adaptive

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// Writes replace all mutable fields; a nil expiry marshals as null, not omission.
type timeoutOverrideRequest struct {
	SubjectType string  `json:"subjectType"`
	SubjectID   string  `json:"subjectId"`
	EndpointID  string  `json:"endpointId"`
	Timeout     string  `json:"timeout"`
	ExpiresAt   *string `json:"expiresAt"`
	Reason      string  `json:"reason"`
}

type timeoutOverrideRecord struct {
	timeoutOverrideRequest
	ID string `json:"id"`
}

func formatOverrideExpiry(expiry time.Time) string {
	// Send PostgreSQL's storage precision so refresh returns the same value.
	return expiry.UTC().Truncate(time.Microsecond).Format(time.RFC3339Nano)
}

func (r timeoutOverrideRecord) state() ServiceAccountTimeoutOverrideState {
	return ServiceAccountTimeoutOverrideState{ServiceAccountTimeoutOverrideArgs{
		SubjectType: r.SubjectType, SubjectId: r.SubjectID, EndpointId: strPtrOrNil(r.EndpointID),
		Timeout: r.Timeout, ExpiresAt: r.ExpiresAt, Reason: r.Reason,
	}}
}

// timeoutOverride returns a nil record for a confirmed missing GET, or a
// successful/already-completed DELETE. Route-level 404s are errors, not absence.
func (c *Client) timeoutOverride(ctx context.Context, method, id string, payload any) (*timeoutOverrideRecord, error) {
	endpoint := c.workspaceURL + "/terraform/workspace/account/timeout/overrides"
	wantStatus := http.StatusOK
	switch method {
	case http.MethodPost:
		wantStatus = http.StatusCreated
	case http.MethodDelete:
		wantStatus = http.StatusNoContent
	}
	if method != http.MethodPost {
		if id == "" || id == "." || id == ".." {
			return nil, fmt.Errorf("invalid service account timeout override ID %q", id)
		}
		endpoint += "/" + url.PathEscape(id)
	}
	var body io.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(b)
	}
	op := fmt.Sprintf("%s service account timeout override", method)
	if id != "" {
		op += fmt.Sprintf(" %q", id)
	}
	req, err := http.NewRequest(method, endpoint, body)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.do(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, (1<<20)+1))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	if len(data) > 1<<20 {
		return nil, fmt.Errorf("%s: response exceeds 1 MiB", op)
	}
	if res.StatusCode != wantStatus {
		var fault struct {
			Code  string `json:"code"`
			Error string `json:"error"`
		}
		if json.Unmarshal(data, &fault) != nil {
			fault.Code, fault.Error = "", ""
		}
		if res.StatusCode == http.StatusNotFound && fault.Code == "timeout_override_not_found" && (method == http.MethodGet || method == http.MethodDelete) {
			return nil, nil
		}
		if res.StatusCode == http.StatusConflict && method == http.MethodPost {
			return nil, fmt.Errorf("%s: HTTP 409; an override already exists for this subject and endpoint scope; import it by its Adaptive override ID instead", op)
		}
		if fault.Error == "" {
			if res.StatusCode == http.StatusNotFound {
				fault.Error = "check that the Adaptive backend exposes the service-account timeout override API"
			}
			if fault.Error == "" {
				fault.Error = http.StatusText(res.StatusCode)
			}
		}
		return nil, fmt.Errorf("%s: HTTP %d: %s", op, res.StatusCode, fault.Error)
	}
	if method == http.MethodDelete {
		return nil, nil
	}
	var response struct {
		timeoutOverrideRecord
		EndpointID *string         `json:"endpointId"`
		ExpiresAt  json.RawMessage `json:"expiresAt"`
	}
	if err := json.Unmarshal(data, &response); err != nil {
		return nil, fmt.Errorf("%s: invalid response: %w", op, err)
	}
	if response.EndpointID == nil || len(response.ExpiresAt) == 0 {
		return nil, fmt.Errorf("%s: response requires a string endpointId and an explicit expiresAt", op)
	}
	row := response.timeoutOverrideRecord
	row.EndpointID = *response.EndpointID
	if err := json.Unmarshal(response.ExpiresAt, &row.ExpiresAt); err != nil {
		return nil, fmt.Errorf("%s: invalid response expiry: %w", op, err)
	}
	if row.ID == "" || (id != "" && row.ID != id) {
		return nil, fmt.Errorf("%s: unexpected response ID %q", op, row.ID)
	}
	if (row.SubjectType != "user" && row.SubjectType != "team") || row.SubjectID == "" || row.Reason == "" || !validOverrideTimeout(row.Timeout) {
		return nil, fmt.Errorf("%s: response is missing valid subject, reason, or timeout fields", op)
	}
	if row.ExpiresAt != nil {
		expiry, err := time.Parse(time.RFC3339, *row.ExpiresAt)
		if err != nil {
			return nil, fmt.Errorf("%s: invalid response expiry: %w", op, err)
		}
		row.ExpiresAt = strPtrOrNil(formatOverrideExpiry(expiry))
	}
	return &row, nil
}
