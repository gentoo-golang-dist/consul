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

	identity, rule, err := op.srv.ResolveTokenToIdentityAndAuthorizer(args.Token)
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

	signed := op.srv.licenseManager.SignedLicense()

	if signed != "" {
		reply.Signed = signed
		reply.Valid = true
	} else {
		reply.Valid = false
		reply.Signed = ""
	}
	return nil
}
