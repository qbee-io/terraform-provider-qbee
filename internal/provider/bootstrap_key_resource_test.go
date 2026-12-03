package provider

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	acctest "github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccBootstrapKeyResource(t *testing.T) {
	acctest.Test(t, acctest.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []acctest.TestStep{
			// Create and Read testing
			{
				Config: providerConfig + `
resource "qbee_bootstrap_key" "test" {
  group_id = "terraform:acctest:group"
  auto_accept = true
}
`,
				Check: acctest.ComposeAggregateTestCheckFunc(
					acctest.TestCheckResourceAttrSet("qbee_bootstrap_key.test", "id"),
					acctest.TestCheckResourceAttr("qbee_bootstrap_key.test", "group_id", "terraform:acctest:group"),
					acctest.TestCheckResourceAttr("qbee_bootstrap_key.test", "auto_accept", "true"),
				),
			},
			// Update
			{
				Config: providerConfig + `
resource "qbee_bootstrap_key" "test" {
  group_id = "terraform:acctest:other-group"
  auto_accept = false
}
`,
				Check: acctest.ComposeAggregateTestCheckFunc(
					acctest.TestCheckResourceAttrSet("qbee_bootstrap_key.test", "id"),
					acctest.TestCheckResourceAttr("qbee_bootstrap_key.test", "group_id", "terraform:acctest:other-group"),
					acctest.TestCheckResourceAttr("qbee_bootstrap_key.test", "auto_accept", "false"),
				),
			},
			// Import testing
			{
				ResourceName:      "qbee_bootstrap_key.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// testBootstrapKey is a fake bootstrap key used to check that the key is not exposed in diagnostics.
// It uses the alphabet of the real keys, which are web-safe base64 encoded, with padding to cover every character.
const testBootstrapKey = "dGVzdC1ib290c3RyYXAta2V5_-9zZWNyZXQ="

// TestBootstrapKeyResourceDoesNotExposeKeyInDiagnostics checks that a failing API request does not put the bootstrap key
// into diagnostics, which Terraform prints verbatim even though the attribute is marked as sensitive.
func TestBootstrapKeyResourceDoesNotExposeKeyInDiagnostics(t *testing.T) {
	ctx := context.Background()

	type failure struct {
		handler http.HandlerFunc
		// inResponseBody is set when the key is exposed by the response body, which only some requests read.
		inResponseBody bool
		// forExistingKey is set when the failure can only happen for a key which already exists.
		forExistingKey bool
	}

	failures := map[string]failure{
		// The API client puts the request URL, which includes the key, in the error.
		"transport error": {
			handler: func(w http.ResponseWriter, _ *http.Request) {
				conn, _, err := http.NewResponseController(w).Hijack()
				if err != nil {
					panic(err)
				}

				_ = conn.Close()
			},
		},
		// The API client puts the response body, which includes the key, in the error.
		"malformed response": {
			handler: func(w http.ResponseWriter, _ *http.Request) {
				_, _ = fmt.Fprintf(w, `{"%s": {"group_id": `, testBootstrapKey)
			},
			inResponseBody: true,
		},
		"unexpected response": {
			handler: func(w http.ResponseWriter, _ *http.Request) {
				_, _ = fmt.Fprintf(w, `{"%s": "not an object"}`, testBootstrapKey)
			},
			inResponseBody: true,
		},
		"API error with the key": {
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusNotFound)
				_, _ = fmt.Fprintf(w, `{"error": "bootstrap key %s not found"}`, testBootstrapKey)
			},
			forExistingKey: true,
		},
	}

	model := bootstrapKeyResourceModel{
		Id:         types.StringValue(testBootstrapKey),
		GroupId:    types.StringValue("group"),
		AutoAccept: types.BoolValue(true),
	}

	create := func(r *bootstrapKeyResource) diag.Diagnostics {
		resp := resource.CreateResponse{State: tfsdk.State{Schema: testBootstrapKeySchema(ctx, r)}}
		r.Create(ctx, resource.CreateRequest{Plan: testBootstrapKeyPlan(ctx, t, r, model)}, &resp)

		return resp.Diagnostics
	}

	type operation struct {
		run func(r *bootstrapKeyResource) diag.Diagnostics
		// newKeyCreated lets the request creating a new key succeed, so the following requests, which use the key, fail.
		newKeyCreated bool
		// readsResponseBody is set when the failing request reads the response body.
		readsResponseBody bool
		// existingKey is set when the failing request is for a key which already exists.
		existingKey bool
	}

	operations := map[string]operation{
		// The key is not known before the request creating it succeeds, so it can't be redacted from that response body.
		"create": {
			run: create,
		},
		"create with a new key": {
			run:           create,
			newKeyCreated: true,
			existingKey:   true,
		},
		"read": {
			run: func(r *bootstrapKeyResource) diag.Diagnostics {
				state := testBootstrapKeyState(ctx, t, r, model)
				resp := resource.ReadResponse{State: state}
				r.Read(ctx, resource.ReadRequest{State: state}, &resp)

				return resp.Diagnostics
			},
			readsResponseBody: true,
			existingKey:       true,
		},
		"update": {
			run: func(r *bootstrapKeyResource) diag.Diagnostics {
				state := testBootstrapKeyState(ctx, t, r, model)
				resp := resource.UpdateResponse{State: state}
				r.Update(ctx, resource.UpdateRequest{Plan: testBootstrapKeyPlan(ctx, t, r, model), State: state}, &resp)

				return resp.Diagnostics
			},
			existingKey: true,
		},
		"delete": {
			run: func(r *bootstrapKeyResource) diag.Diagnostics {
				state := testBootstrapKeyState(ctx, t, r, model)
				resp := resource.DeleteResponse{State: state}
				r.Delete(ctx, resource.DeleteRequest{State: state}, &resp)

				return resp.Diagnostics
			},
			existingKey: true,
		},
	}

	for operationName, operation := range operations {
		for failureName, failure := range failures {
			if failure.inResponseBody && !operation.readsResponseBody {
				continue
			}

			if failure.forExistingKey && !operation.existingKey {
				continue
			}

			t.Run(operationName+"/"+failureName, func(t *testing.T) {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if operation.newKeyCreated && r.Method == http.MethodPost {
						_, _ = fmt.Fprintf(w, `{"%s": {}}`, testBootstrapKey)
						return
					}

					failure.handler(w, r)
				}))
				defer server.Close()

				r := &bootstrapKeyResource{resourceBase: newResourceBase("bootstrap_key")}
				r.client = NewClient()
				r.client.WithBaseURL(server.URL).WithAuthToken("test")

				diags := operation.run(r)
				if !diags.HasError() {
					t.Fatal("expected an error diagnostic")
				}

				for _, d := range diags {
					if strings.Contains(d.Summary(), testBootstrapKey) || strings.Contains(d.Detail(), testBootstrapKey) {
						t.Errorf("diagnostic contains the bootstrap key: %s: %s", d.Summary(), d.Detail())
					}
				}
			})
		}
	}
}

func testBootstrapKeySchema(ctx context.Context, r *bootstrapKeyResource) schema.Schema {
	var resp resource.SchemaResponse

	r.Schema(ctx, resource.SchemaRequest{}, &resp)

	return resp.Schema
}

func testBootstrapKeyState(ctx context.Context, t *testing.T, r *bootstrapKeyResource, model bootstrapKeyResourceModel) tfsdk.State {
	t.Helper()

	state := tfsdk.State{Schema: testBootstrapKeySchema(ctx, r)}
	if diags := state.Set(ctx, &model); diags.HasError() {
		t.Fatalf("error setting the state: %v", diags)
	}

	return state
}

func testBootstrapKeyPlan(ctx context.Context, t *testing.T, r *bootstrapKeyResource, model bootstrapKeyResourceModel) tfsdk.Plan {
	t.Helper()

	plan := tfsdk.Plan{Schema: testBootstrapKeySchema(ctx, r)}
	if diags := plan.Set(ctx, &model); diags.HasError() {
		t.Fatalf("error setting the plan: %v", diags)
	}

	return plan
}
