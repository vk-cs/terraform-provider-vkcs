package kms

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/clients"
	"github.com/vk-cs/terraform-provider-vkcs/vkcs/internal/util/errutil"
)

var _ datasource.DataSourceWithConfigure = (*datakeyDataSource)(nil)

func NewDataKeyDataSource() datasource.DataSource {
	return &datakeyDataSource{}
}

type datakeyDataSource struct {
	config clients.Config
}

type datakeyDataSourceModel struct {
	ID types.String `tfsdk:"id"`
	// request
	Name types.String `tfsdk:"name"`
	Type types.String `tfsdk:"type"`
	// response
	Ciphertext types.String `tfsdk:"ciphertext"`
	Plaintext  types.String `tfsdk:"plaintext"`
}

func (r *datakeyDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_kms_data_key"
}

func (r *datakeyDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData != nil {
		r.config = req.ProviderData.(clients.Config)
	}
}

func (r *datakeyDataSource) Schema(ctx context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Data source that generates a new high-entropy data key and returns it encrypted with the named KMS key",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Hexadecimal SHA-256 hash of the returned ciphertext and plaintext",
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "Name of the KMS key used to encrypt the generated data key",
			},
			"type": schema.StringAttribute{
				Required:    true,
				Description: "Type of the data key to generate: `plaintext` returns both the plaintext and the encrypted data key, `wrapped` returns only the encrypted data key",
			},
			"ciphertext": schema.StringAttribute{
				Computed:    true,
				Description: "Generated data key encrypted with the named KMS key",
			},
			"plaintext": schema.StringAttribute{
				Computed:    true,
				Sensitive:   true,
				Description: "Generated data key in plaintext, encoded in Base64. Empty when `type` is `wrapped`",
			},
		},
	}
}

func (r *datakeyDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data datakeyDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	config := r.config
	kmsV1Client, err := config.KMSV1Client(config.GetRegion())
	if err != nil {
		resp.Diagnostics.AddError("Error creating VKCS KMS client", err.Error())
		return
	}

	name := data.Name.ValueString()
	typeEnc := data.Type.ValueString()

	var plaintext, ciphertext string
	err = waitForKMSOperation(ctx, func() (bool, error) {
		var err error
		plaintext, ciphertext, err = createDataKey(kmsV1Client, typeEnc, name)
		if errutil.IsNotFound(err) {
			return false, nil
		}
		return err == nil, err
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating datakey", err.Error())
		return
	}

	hash := sha256.Sum256([]byte(ciphertext + plaintext))

	data.ID = types.StringValue(hex.EncodeToString(hash[:]))
	data.Ciphertext = types.StringValue(ciphertext)
	data.Plaintext = types.StringValue(plaintext)

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
