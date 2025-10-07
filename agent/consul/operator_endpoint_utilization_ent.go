//go:build consulent

// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: BUSL-1.1

package consul

import (
	"encoding/json"
	"fmt"

	"github.com/hashicorp/consul/acl"
	reporting "github.com/hashicorp/consul/agent/consul/reporting"
	"github.com/hashicorp/consul/agent/structs"
	csnap "github.com/hashicorp/go-census/v2/snapshot"
)

func (op *Operator) UtilizationBundle(args *structs.UtilizationBundleRequest, reply *structs.UtilizationBundleResponse) error {
	if reply == nil {
		return fmt.Errorf("nil reply provided for utilization bundle request")
	}
	if args == nil {
		args = &structs.UtilizationBundleRequest{}
	}

	if done, err := op.srv.ForwardRPC("Operator.UtilizationBundle", args, reply); done {
		return err
	}

	var authzContext acl.AuthorizerContext
	authz, err := op.srv.ResolveTokenAndDefaultMeta(args.Token, &args.EnterpriseMeta, &authzContext)

	if err != nil {
		return err
	}
	if err := op.srv.validateEnterpriseRequest(&args.EnterpriseMeta, false); err != nil {
		return err
	}
	if err := authz.ToAllowAuthorizer().OperatorReadAllowed(&authzContext); err != nil {
		return err
	}

	rm := op.srv.reportingManager
	if rm == nil {
		return fmt.Errorf("reporting manager not initialized")
	}
	if rm.CAgent == nil {
		return fmt.Errorf("reporting agent not initialized")
	}

	snapshots, index, err := op.collectSnapshots(rm, args.TodayOnly)
	if err != nil {
		return err
	}

	customerID, err := rm.ResolveCustomerID()
	if err != nil {
		return err
	}

	bundle, err := rm.GetBundle(customerID, snapshots)
	if err != nil {
		return err
	}

	payload, err := json.Marshal(bundle)
	if err != nil {
		return fmt.Errorf("failed to marshal utilization bundle: %w", err)
	}

	reply.Bundle = payload
	reply.QueryMeta.Index = index
	reply.QueryMeta.KnownLeader = op.srv.IsLeader()

	op.logManualExport(args, len(snapshots))

	if args.SendReport {
		if err := rm.SendManualBundle(payload); err != nil {
			return err
		}
		op.logger.Info("manual utilization bundle sent to HashiCorp", "snapshots", len(snapshots))
	}

	return nil
}

func (op *Operator) collectSnapshots(rm *reporting.ReportingManager, todayOnly bool) ([]csnap.Snapshot, uint64, error) {
	if !todayOnly {
		index, snapshots, err := rm.ListAllSnapshots()
		if err != nil {
			return nil, 0, err
		}
		if len(snapshots) == 0 {
			return nil, 0, fmt.Errorf("no utilization snapshots available")
		}
		return snapshots, index, nil
	}

	if err := rm.RunManualCensusSnapshot(); err != nil {
		return nil, 0, err
	}

	index, snapshots, err := rm.ListAllSnapshots()
	if err != nil {
		return nil, 0, err
	}
	if len(snapshots) == 0 {
		return nil, 0, fmt.Errorf("no utilization snapshots available")
	}

	latest := snapshots[len(snapshots)-1]
	return []csnap.Snapshot{latest}, index, nil
}

func (op *Operator) logManualExport(args *structs.UtilizationBundleRequest, snapshotCount int) {
	fields := []interface{}{"snapshots", snapshotCount, "today_only", args.TodayOnly, "send_report", args.SendReport}
	if args.Message != "" {
		fields = append(fields, "message", args.Message)
	}
	op.logger.Info("manual utilization bundle generated", fields...)
}
