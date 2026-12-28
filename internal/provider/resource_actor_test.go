package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

var actorType = tftypes.Object{AttributeTypes: map[string]tftypes.Type{
	"id":                      tftypes.String,
	"name":                    tftypes.String,
	"email":                   tftypes.String,
	"type":                    tftypes.String,
	"allow_email_otp_sign_in": tftypes.Bool,
}}

// actorValue builds an actor. A nil id is an actor that does not exist yet.
func actorValue(id, actorTypeName any) tftypes.Value {
	return tftypes.NewValue(actorType, map[string]tftypes.Value{
		"id":                      tftypes.NewValue(tftypes.String, id),
		"name":                    tftypes.NewValue(tftypes.String, "Jane"),
		"email":                   tftypes.NewValue(tftypes.String, "jane@example.com"),
		"type":                    tftypes.NewValue(tftypes.String, actorTypeName),
		"allow_email_otp_sign_in": tftypes.NewValue(tftypes.Bool, false),
	})
}

// planActor plans the change from prior to planned the way Terraform does.
func planActor(t *testing.T, prior, planned tftypes.Value) []*tfprotov6.Diagnostic {
	t.Helper()
	dynamic := func(value tftypes.Value) *tfprotov6.DynamicValue {
		d, err := tfprotov6.NewDynamicValue(actorType, value)
		if err != nil {
			t.Fatal(err)
		}
		return &d
	}
	server := providerserver.NewProtocol6(New("test")())()
	resp, err := server.PlanResourceChange(context.Background(), &tfprotov6.PlanResourceChangeRequest{
		TypeName:         "firezone_actor",
		PriorState:       dynamic(prior),
		ProposedNewState: dynamic(planned),
		Config:           dynamic(planned),
	})
	if err != nil {
		t.Fatal(err)
	}
	return resp.Diagnostics
}

// The Firezone API refuses to create admins and to promote users to admin, so
// the plan must fail instead of the apply.
func TestActorPlanRejectsNewAdmins(t *testing.T) {
	none := tftypes.NewValue(actorType, nil)

	for name, tc := range map[string]struct {
		prior, planned tftypes.Value
		rejected       bool
	}{
		"create admin":        {none, actorValue(nil, "account_admin_user"), true},
		"promote user":        {actorValue("actor-1", "account_user"), actorValue("actor-1", "account_admin_user"), true},
		"create user":         {none, actorValue(nil, "account_user"), false},
		"keep existing admin": {actorValue("actor-1", "account_admin_user"), actorValue("actor-1", "account_admin_user"), false},
		"destroy admin":       {actorValue("actor-1", "account_admin_user"), none, false},
		"type not known yet":  {none, actorValue(nil, tftypes.UnknownValue), false},
	} {
		t.Run(name, func(t *testing.T) {
			diags := planActor(t, tc.prior, tc.planned)

			if !tc.rejected {
				if len(diags) != 0 {
					t.Fatalf("got %q (%s), want no diagnostics", diags[0].Summary, diags[0].Detail)
				}
				return
			}
			if len(diags) != 1 || diags[0].Severity != tfprotov6.DiagnosticSeverityError {
				t.Fatalf("got %d diagnostics, want one error", len(diags))
			}
			if want := tftypes.NewAttributePath().WithAttributeName("type"); !diags[0].Attribute.Equal(want) {
				t.Errorf("error is on %s, want %s", diags[0].Attribute, want)
			}
		})
	}
}
