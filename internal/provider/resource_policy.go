package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ resource.Resource = &PolicyResource{}
var _ resource.ResourceWithImportState = &PolicyResource{}

func NewPolicyResource() resource.Resource {
	return &PolicyResource{}
}

type PolicyResource struct {
	client *Client
}

type PolicyResourceModel struct {
	ID          types.String `tfsdk:"id"`
	Description types.String `tfsdk:"description"`
	GroupID     types.String `tfsdk:"group_id"`
	ResourceID  types.String `tfsdk:"resource_id"`
	Postures    types.String `tfsdk:"postures"`
}

func (r *PolicyResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_policy"
}

func (r *PolicyResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Firezone Policy resource",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Policy ID",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Policy description",
				Optional:            true,
			},
			"group_id": schema.StringAttribute{
				MarkdownDescription: "Group ID",
				Required:            true,
			},
			"resource_id": schema.StringAttribute{
				MarkdownDescription: "Resource ID",
				Required:            true,
			},
			"postures": schema.StringAttribute{
				MarkdownDescription: "Device posture expression that a client must satisfy, as a JSON object. " +
					"Use `jsonencode`. Remove the attribute to remove the requirement. " +
					"The Firezone account needs the device posture feature. " +
					"A change revokes the active authorizations of this policy.",
				Optional:   true,
				Validators: []validator.String{jsonObjectValidator{}},
			},
		},
	}
}

func (r *PolicyResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	client, ok := req.ProviderData.(*Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Resource Configure Type", "Expected *Client")
		return
	}

	r.client = client
}

func (r *PolicyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data PolicyResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body, err := r.client.doRequest("POST", "/policies", policyRequestBody(data))
	if err != nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to create policy: %s", err))
		return
	}

	var result struct {
		Data struct {
			ID          string `json:"id"`
			Description string `json:"description"`
			GroupID     string `json:"group_id"`
			ResourceID  string `json:"resource_id"`
			Postures    any    `json:"postures"`
		} `json:"data"`
	}

	if err := json.Unmarshal(body, &result); err != nil {
		resp.Diagnostics.AddError("Parse Error", fmt.Sprintf("Unable to parse response: %s", err))
		return
	}

	data.ID = types.StringValue(result.Data.ID)
	data.Description = types.StringValue(result.Data.Description)
	data.GroupID = types.StringValue(result.Data.GroupID)
	data.ResourceID = types.StringValue(result.Data.ResourceID)
	data.Postures = posturesFromAPI(data.Postures, result.Data.Postures)

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *PolicyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data PolicyResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body, err := r.client.doRequest("GET", "/policies/"+data.ID.ValueString(), nil)
	if err != nil {
		// Check if it's a 404 error (resource deleted outside Terraform)
		if strings.Contains(err.Error(), "404") || strings.Contains(err.Error(), "Not Found") {
			// Resource no longer exists, remove from state
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to read policy: %s", err))
		return
	}

	var result struct {
		Data struct {
			ID          string `json:"id"`
			Description string `json:"description"`
			GroupID     string `json:"group_id"`
			ResourceID  string `json:"resource_id"`
			Postures    any    `json:"postures"`
		} `json:"data"`
	}

	if err := json.Unmarshal(body, &result); err != nil {
		resp.Diagnostics.AddError("Parse Error", fmt.Sprintf("Unable to parse response: %s", err))
		return
	}

	data.Description = types.StringValue(result.Data.Description)
	data.GroupID = types.StringValue(result.Data.GroupID)
	data.ResourceID = types.StringValue(result.Data.ResourceID)
	data.Postures = posturesFromAPI(data.Postures, result.Data.Postures)

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *PolicyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data PolicyResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body, err := r.client.doRequest("PUT", "/policies/"+data.ID.ValueString(), policyRequestBody(data))
	if err != nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to update policy: %s", err))
		return
	}

	var result struct {
		Data struct {
			ID          string `json:"id"`
			Description string `json:"description"`
			GroupID     string `json:"group_id"`
			ResourceID  string `json:"resource_id"`
			Postures    any    `json:"postures"`
		} `json:"data"`
	}

	if err := json.Unmarshal(body, &result); err != nil {
		resp.Diagnostics.AddError("Parse Error", fmt.Sprintf("Unable to parse response: %s", err))
		return
	}

	data.Description = types.StringValue(result.Data.Description)
	data.GroupID = types.StringValue(result.Data.GroupID)
	data.ResourceID = types.StringValue(result.Data.ResourceID)
	data.Postures = posturesFromAPI(data.Postures, result.Data.Postures)

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *PolicyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data PolicyResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	_, err := r.client.doRequest("DELETE", "/policies/"+data.ID.ValueString(), nil)
	if err != nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to delete policy: %s", err))
		return
	}
}

func (r *PolicyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// policyRequestBody always sends postures. The portal keeps the stored
// expression when the field is missing, and clears it only for null.
func policyRequestBody(data PolicyResourceModel) map[string]interface{} {
	var postures interface{}
	if !data.Postures.IsNull() {
		postures = json.RawMessage(data.Postures.ValueString())
	}

	return map[string]interface{}{
		"policy": map[string]interface{}{
			"description": data.Description.ValueString(),
			"group_id":    data.GroupID.ValueString(),
			"resource_id": data.ResourceID.ValueString(),
			"postures":    postures,
		},
	}
}

// posturesFromAPI returns the expression that the portal stores. It keeps the
// current text when both mean the same, so that formatting causes no diff.
func posturesFromAPI(current types.String, stored any) types.String {
	if stored == nil {
		return types.StringNull()
	}

	var configured any
	if err := json.Unmarshal([]byte(current.ValueString()), &configured); err == nil &&
		reflect.DeepEqual(withoutPostureDefaults(configured), withoutPostureDefaults(stored)) {
		return current
	}

	// stored was decoded from JSON, so it always encodes.
	encoded, _ := json.Marshal(stored)
	return types.StringValue(string(encoded))
}

// withoutPostureDefaults drops what the portal leaves out of its response: a
// null value and the default `"rows": "any"`.
func withoutPostureDefaults(node any) any {
	switch node := node.(type) {
	case map[string]any:
		result := map[string]any{}
		for key, value := range node {
			if value == nil || (key == "rows" && value == "any") {
				continue
			}
			result[key] = withoutPostureDefaults(value)
		}
		return result
	case []any:
		result := make([]any, len(node))
		for i, value := range node {
			result[i] = withoutPostureDefaults(value)
		}
		return result
	default:
		return node
	}
}

// jsonObjectValidator rejects a string that is not a JSON object.
type jsonObjectValidator struct{}

func (jsonObjectValidator) Description(context.Context) string {
	return "value must be a JSON object"
}

func (v jsonObjectValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v jsonObjectValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	var object map[string]any
	if err := json.Unmarshal([]byte(req.ConfigValue.ValueString()), &object); err != nil || object == nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid JSON", v.Description(ctx))
	}
}
