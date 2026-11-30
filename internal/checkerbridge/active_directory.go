package checkerbridge

import (
	"context"
	"strings"

	"github.com/infrahealth/desktop/internal/checker/activedirectory"
	"github.com/infrahealth/desktop/internal/credential"
	"github.com/infrahealth/desktop/internal/domain"
	"github.com/infrahealth/desktop/internal/processutil"
	"github.com/infrahealth/desktop/internal/security"
)

type activeDirectoryChecker struct {
	credentials    credential.Provider
	checkerFactory func(*processutil.NetworkCredentials) *activedirectory.DomainChecker
}

func newActiveDirectoryChecker(provider credential.Provider) *activeDirectoryChecker {
	return &activeDirectoryChecker{credentials: provider}
}

func (c *activeDirectoryChecker) Metadata() domain.CheckerMetadata {
	return activedirectory.NewDomainChecker().Metadata()
}
func (c *activeDirectoryChecker) Validate(target domain.Target) []domain.ValidationError {
	return activedirectory.NewDomainChecker().Validate(target)
}

func adUsesCredential(target domain.Target) bool {
	return strings.EqualFold(strings.TrimSpace(target.Configuration["authenticationMode"]), "credential")
}

func (c *activeDirectoryChecker) checkerFor(target domain.Target, material credential.Material) (*activedirectory.DomainChecker, capabilityDiagnostic) {
	if validation := c.Validate(target); len(validation) > 0 {
		return nil, capabilityDiagnostic{code: "invalid_configuration", message: validation[0].Message}
	}
	var network *processutil.NetworkCredentials
	if adUsesCredential(target) {
		if material.Username == "" || material.Password == "" {
			return nil, capabilityDiagnostic{code: "credential_unavailable", message: "A domain username/password Credential Profile is required"}
		}
		credentials, err := processutil.NewNetworkCredentials(material.Username, material.Password, target.Configuration["domain"])
		if err != nil {
			return nil, capabilityDiagnostic{code: "invalid_credential", message: err.Error()}
		}
		network = &credentials
	}
	if c.checkerFactory != nil {
		return c.checkerFactory(network), capabilityDiagnostic{}
	}
	commands := activedirectory.NewNativeCommandRunner()
	commands.NetworkCredentials = network
	return activedirectory.NewDomainChecker(activedirectory.Dependencies{Commands: commands}), capabilityDiagnostic{}
}

func (c *activeDirectoryChecker) TestConnection(ctx context.Context, target domain.Target) domain.ConnectionResult {
	var material credential.Material
	if adUsesCredential(target) {
		var diagnostic capabilityDiagnostic
		material, diagnostic = resolveCredential(ctx, c.credentials, target.CredentialProfileID)
		if diagnostic.present() {
			return unknownConnection("Active Directory", diagnostic)
		}
	}
	return c.TestConnectionWithCredentials(ctx, target, material)
}

func (c *activeDirectoryChecker) TestConnectionWithCredentials(ctx context.Context, target domain.Target, material credential.Material) domain.ConnectionResult {
	checker, diagnostic := c.checkerFor(target, material)
	if diagnostic.present() {
		return unknownConnection("Active Directory", diagnostic)
	}
	result := checker.TestConnection(ctx, target)
	result.Summary = security.NewRedactor(material.Password).String(result.Summary)
	return result
}

func (c *activeDirectoryChecker) Run(ctx context.Context, request domain.RunRequest, sink func(domain.ProgressEvent)) domain.Result {
	var material credential.Material
	if adUsesCredential(request.Target) {
		var diagnostic capabilityDiagnostic
		material, diagnostic = resolveCredential(ctx, c.credentials, credentialReference(request))
		if diagnostic.present() {
			return unknownResult(request, activedirectory.CheckerVersion, "Active Directory", diagnostic)
		}
	}
	checker, diagnostic := c.checkerFor(request.Target, material)
	if diagnostic.present() {
		return unknownResult(request, activedirectory.CheckerVersion, "Active Directory", diagnostic)
	}
	redactor := security.NewRedactor(material.Password)
	var safeSink func(domain.ProgressEvent)
	if sink != nil {
		safeSink = func(event domain.ProgressEvent) { event.Message = redactor.String(event.Message); sink(event) }
	}
	return redactor.SafeResult(checker.Run(ctx, request, safeSink))
}
