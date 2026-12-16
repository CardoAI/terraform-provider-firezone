package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

const minVersion = `{"field":"firezone.last_seen_version","op":"gte","value":"1.5.22"}`

// fakePortal keeps one policy and follows the portal's contract for postures:
// an omitted field is preserved on update, and null clears it.
type fakePortal struct {
	policy         map[string]any
	ignorePostures bool
}

func (p *fakePortal) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost || r.Method == http.MethodPut {
		var body struct {
			Policy map[string]any `json:"policy"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if p.policy == nil {
			p.policy = map[string]any{"id": "policy-1", "postures": nil}
		}
		for key, value := range body.Policy {
			if key == "postures" && p.ignorePostures {
				continue
			}
			p.policy[key] = value
		}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"data": p.policy})
}

func newPolicyResource(t *testing.T, portal *fakePortal) (*PolicyResource, schema.Schema) {
	t.Helper()
	server := httptest.NewServer(portal)
	t.Cleanup(server.Close)

	r := &PolicyResource{client: NewClient(server.URL, "test")}
	var resp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &resp)
	return r, resp.Schema
}

// policyState builds a policy. A nil postures leaves the attribute unset.
func policyState(t *testing.T, s schema.Schema, postures any) tfsdk.State {
	t.Helper()
	ctx := context.Background()
	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
	values := map[string]any{
		"id": "policy-1", "description": "test", "group_id": "group-1", "resource_id": "resource-1",
	}
	if postures != nil {
		values["postures"] = postures
	}
	for name, value := range values {
		if diags := state.SetAttribute(ctx, path.Root(name), value); diags.HasError() {
			t.Fatalf("set %s: %v", name, diags)
		}
	}
	return state
}

func posturesOf(t *testing.T, state tfsdk.State) types.String {
	t.Helper()
	var value types.String
	if diags := state.GetAttribute(context.Background(), path.Root("postures"), &value); diags.HasError() {
		t.Fatalf("get postures: %v", diags)
	}
	return value
}

func decode(t *testing.T, s string) any {
	t.Helper()
	var value any
	if err := json.Unmarshal([]byte(s), &value); err != nil {
		t.Fatal(err)
	}
	return value
}

func create(t *testing.T, r *PolicyResource, s schema.Schema, postures any) tfsdk.State {
	t.Helper()
	plan := policyState(t, s, postures)
	resp := resource.CreateResponse{State: plan}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: plan.Raw}}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("create: %v", resp.Diagnostics)
	}
	return resp.State
}

func read(t *testing.T, r *PolicyResource, state tfsdk.State) tfsdk.State {
	t.Helper()
	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("read: %v", resp.Diagnostics)
	}
	return resp.State
}

func TestPolicyCreateSendsPostures(t *testing.T) {
	portal := &fakePortal{}
	r, s := newPolicyResource(t, portal)

	state := create(t, r, s, minVersion)

	if want := decode(t, minVersion); !reflect.DeepEqual(portal.policy["postures"], want) {
		t.Errorf("portal stored %v, want %v", portal.policy["postures"], want)
	}
	if got := posturesOf(t, state).ValueString(); got != minVersion {
		t.Errorf("state has %q, want %q", got, minVersion)
	}
}

func TestPolicyUpdateWithoutPosturesClearsThem(t *testing.T) {
	portal := &fakePortal{policy: map[string]any{"id": "policy-1", "postures": decode(t, minVersion)}}
	r, s := newPolicyResource(t, portal)

	plan := policyState(t, s, nil)
	resp := resource.UpdateResponse{State: plan}
	r.Update(context.Background(), resource.UpdateRequest{Plan: tfsdk.Plan{Schema: s, Raw: plan.Raw}}, &resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("update: %v", resp.Diagnostics)
	}
	if portal.policy["postures"] != nil {
		t.Errorf("portal still has %v, want none", portal.policy["postures"])
	}
	if got := posturesOf(t, resp.State); !got.IsNull() {
		t.Errorf("state has %s, want null", got)
	}
}

func TestPolicyReadKeepsEquivalentPostures(t *testing.T) {
	// The portal leaves out the default "rows" and does not keep formatting.
	configured := `{
		"op": "is", "field": "intune.compliance_state", "value": "compliant", "rows": "any"
	}`
	portal := &fakePortal{policy: map[string]any{
		"id":       "policy-1",
		"postures": decode(t, `{"field":"intune.compliance_state","op":"is","value":"compliant"}`),
	}}
	r, s := newPolicyResource(t, portal)

	state := read(t, r, policyState(t, s, configured))

	if got := posturesOf(t, state).ValueString(); got != configured {
		t.Errorf("state has %q, want the configured text unchanged", got)
	}
}

func TestPolicyReadReportsPosturesChangedInPortal(t *testing.T) {
	for name, tc := range map[string]struct{ state, portal, want any }{
		"added":   {nil, minVersion, minVersion},
		"changed": {strings.Replace(minVersion, "1.5.22", "1.5.0", 1), minVersion, minVersion},
		"removed": {minVersion, nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			portal := &fakePortal{policy: map[string]any{"id": "policy-1", "postures": nil}}
			if tc.portal != nil {
				portal.policy["postures"] = decode(t, tc.portal.(string))
			}
			r, s := newPolicyResource(t, portal)

			got := posturesOf(t, read(t, r, policyState(t, s, tc.state)))

			if tc.want == nil && !got.IsNull() {
				t.Errorf("state has %s, want null", got)
			}
			if tc.want != nil && got.ValueString() != tc.want {
				t.Errorf("state has %s, want %s", got, tc.want)
			}
		})
	}
}

// Terraform fails the apply when the new state differs from the plan, so a rule
// that the portal did not store must not be reported as applied.
func TestPolicyCreateDoesNotReportPosturesThePortalIgnored(t *testing.T) {
	r, s := newPolicyResource(t, &fakePortal{ignorePostures: true})

	if got := posturesOf(t, create(t, r, s, minVersion)); !got.IsNull() {
		t.Errorf("state has %s, want null", got)
	}
}

func TestPolicyPosturesValidation(t *testing.T) {
	_, s := newPolicyResource(t, &fakePortal{})
	attribute, ok := s.Attributes["postures"].(schema.StringAttribute)
	if !ok {
		t.Fatal("schema has no string attribute postures")
	}

	for name, tc := range map[string]struct {
		value types.String
		valid bool
	}{
		"object":    {types.StringValue(minVersion), true},
		"null":      {types.StringNull(), true},
		"unknown":   {types.StringUnknown(), true},
		"not JSON":  {types.StringValue(`{"field":`), false},
		"a list":    {types.StringValue(`[]`), false},
		"JSON null": {types.StringValue(`null`), false},
	} {
		t.Run(name, func(t *testing.T) {
			var resp validator.StringResponse
			for _, v := range attribute.Validators {
				v.ValidateString(context.Background(), validator.StringRequest{
					Path: path.Root("postures"), ConfigValue: tc.value,
				}, &resp)
			}
			if valid := !resp.Diagnostics.HasError(); valid != tc.valid {
				t.Errorf("valid = %v, want %v (%v)", valid, tc.valid, resp.Diagnostics)
			}
		})
	}
}
