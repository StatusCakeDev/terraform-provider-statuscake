package provider_test

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/go-version"
	install "github.com/hashicorp/hc-install"
	"github.com/hashicorp/hc-install/checkpoint"
	"github.com/hashicorp/hc-install/fs"
	"github.com/hashicorp/hc-install/product"
	"github.com/hashicorp/hc-install/releases"
	"github.com/hashicorp/hc-install/src"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/StatusCakeDev/terraform-provider-statuscake/v2/internal/provider"
)

// These tests use the provider only through what main does: the server that
// Terraform talks to. Tests that need an API to talk to run only in a
// development build (`-tags dev`), which has the setting that points the
// provider at one. See CONTRIBUTING.md.

// testToken satisfies the provider's validation of the API token. It is not a
// credential.
const testToken = "0123456789abcdefghij0123"

// TestMain removes the provider's settings from the environment, so that the
// tests do not depend on those of whoever runs them. A test that needs one
// sets it. It also makes sure that there is a Terraform CLI to run them with.
func TestMain(m *testing.M) {
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); strings.HasPrefix(name, "STATUSCAKE_") {
			os.Unsetenv(name)
		}
	}
	os.Exit(run(m))
}

// run is separate from TestMain so that its deferred cleanup happens before the
// process exits.
//
// Left to itself the testing framework installs Terraform for each test case
// that cannot find it, so it is found, or installed, once here instead.
func run(m *testing.M) int {
	if os.Getenv("TF_ACC_TERRAFORM_PATH") != "" {
		return m.Run()
	}

	sources := []src.Source{
		&fs.AnyVersion{Product: &product.Terraform},
		&checkpoint.LatestVersion{Product: product.Terraform},
	}
	if v := os.Getenv("TF_ACC_TERRAFORM_VERSION"); v != "" {
		exact, err := version.NewVersion(v)
		if err != nil {
			fmt.Fprintf(os.Stderr, "invalid TF_ACC_TERRAFORM_VERSION: %s\n", err)
			return 1
		}
		sources = []src.Source{&releases.ExactVersion{Product: product.Terraform, Version: exact}}
	}

	ctx := context.Background()
	installer := install.NewInstaller()
	defer func() {
		if err := installer.Remove(ctx); err != nil {
			fmt.Fprintf(os.Stderr, "cannot remove terraform: %s\n", err)
		}
	}()

	path, err := installer.Ensure(ctx, sources)
	switch {
	case err == nil:
		os.Setenv("TF_ACC_TERRAFORM_PATH", path)
	case os.Getenv("CI") != "":
		fmt.Fprintf(os.Stderr, "cannot find or install terraform: %s\n", err)
		return 1
	default:
		errNoCLI = err
	}

	return m.Run()
}

// errNoCLI is why there is no Terraform to run the tests with, if there is none.
var errNoCLI error

// requireCLI skips the test when there is no Terraform (or compatible)
// command-line tool to run it with. In CI its absence stops the run before any
// test does.
func requireCLI(t *testing.T) {
	t.Helper()

	if errNoCLI != nil {
		t.Skipf("cannot find or install terraform: %s", errNoCLI)
	}
}

// providerFactories serves the provider in process, as Terraform would reach it
// over gRPC.
func providerFactories() map[string]func() (tfprotov5.ProviderServer, error) {
	return map[string]func() (tfprotov5.ProviderServer, error){
		"statuscake": func() (tfprotov5.ProviderServer, error) {
			server, err := provider.NewProtoV5Server(context.Background(), "test", "abc123")
			if err != nil {
				return nil, err
			}
			return server(), nil
		},
	}
}

// providerBlock is the provider configuration for the tests, which does not
// limit or retry requests.
func providerBlock() string {
	return fmt.Sprintf(`
		provider "statuscake" {
			api_token = %q
			rps       = 1000
			retries   = 0
		}
	`, testToken)
}

// runSteps runs the steps with the provider, which is not given an API to talk
// to. For steps that Terraform stops before reaching the API.
func runSteps(t *testing.T, steps ...resource.TestStep) {
	t.Helper()
	requireCLI(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV5ProviderFactories: providerFactories(),
		Steps:                    steps,
	})
}
