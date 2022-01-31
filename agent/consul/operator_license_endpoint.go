//go:build consulent
// +build consulent

package consul

import (
	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"

	"github.com/hashicorp/go-version"
)

var (
	// minLicenseDeleteVersion is the minimum version to support license removal
	minLicenseDeleteVersion = version.Must(version.NewVersion("1.8.0"))
)

func convertToAPILicense(l *license.License) *api.License {
	modules := make([]string, len(l.Modules))
	for i, mod := range l.Modules {
		modules[i] = mod.DisplayString()
	}

	return &api.License{
		LicenseID:       l.LicenseID,
		CustomerID:      l.CustomerID,
		InstallationID:  l.InstallationID,
		IssueTime:       l.IssueTime,
		StartTime:       l.StartTime,
		ExpirationTime:  l.ExpirationTime,
		TerminationTime: l.TerminationTime,
		Product:         l.Product,
		Flags:           l.Flags,
		Modules:         modules,
		Features:        l.Features.StringList(),
	}
}

func (op *Operator) getLicense(reply *api.LicenseReply) error {
	lic, err := op.srv.licenseManager.License()
	if err != nil {
		op.logger.Error("failed to retrieve license from the license manager", "error", err)
		return err
	} else if lic != nil {
		reply.Valid = true
		reply.License = convertToAPILicense(lic)
		reply.Warnings = []string{}
	} else {
		reply.Valid = false
		reply.License = nil
		reply.Warnings = append(reply.Warnings, "No license has been set")
	}
	return nil
}

func (op *Operator) LicenseGet(args *structs.LicenseGetRequest, reply *api.LicenseReply) error {
	if done, err := op.srv.ForwardRPC("Operator.LicenseGet", args, reply); done {
		return err
	}

	identity, rule, err := op.srv.ACLResolver.ResolveTokenToIdentityAndAuthorizer(args.Token)
	if err != nil {
		return err
	}
	if err := op.srv.validateEnterpriseToken(identity); err != nil {
		return err
	}
	if rule != nil && rule.OperatorRead(nil) != acl.Allow {
		return acl.ErrPermissionDenied
	}

	return op.getLicense(reply)
}

func (op *Operator) LicenseGetSigned(args *structs.LicenseGetRequest, reply *structs.StoredLicense) error {
	if done, err := op.srv.ForwardRPC("Operator.LicenseGetSigned", args, reply); done {
		return err
	}

	if !op.srv.config.ACLsEnabled {
		return acl.ErrDisabled
	}

	identity, err := op.srv.ResolveTokenToIdentity(args.Token)
	if err != nil {
		return err
	}
	if identity == nil || identity.ID() == structs.ACLTokenAnonymousID {
		// For EULA acceptance/licensing requirements to be met we can only serve the license out to valid users
		// of a cluster. To prove they are an authorized user they must be in possesion of a valid ACL token. The
		// token resolution process does treat the anonymous token as a valid regular token so we are special
		// casing that token and ensuring that we don't allow it to be used. Additionally unlike other ACL checks
		// this one doesn't actually require any privileges. The possession of a valid secret is enough.
		return acl.PermissionDenied("usage of the Operator.LicenseGetSigned RPC requires a non-anonymous valid ACL token")
	}

	signed, builtin := op.srv.licenseManager.SignedLicense()

	// this endpoint is used for client agents to retrieve the signed license from the servers
	// as the builtin license isn't valid on any other node we prevent returning it in this API.
	if signed != "" && !builtin {
		reply.Signed = signed
		reply.Valid = true
	} else {
		reply.Valid = false
		reply.Signed = ""
	}
	return nil
}
