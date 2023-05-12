#!/bin/bash

for i in {1..1}; do
      echo "===> starting $i run" 2>&1 | tee -a outfile

      # go test -timeout 999s -tags consulent -run ^TestBasicConnectService$ github.com/hashicorp/consul/test/integration/consul-container/test/basic -v -follow-log=false

      # go test -timeout 999s -run ^TestLeadershipMetrics$ github.com/hashicorp/consul/test/integration/consul-container/test/metrics -v -follow-log=false

      # go test -timeout 999s -tags consulent -run ^TestStandardUpgradeToTarget_fromLatest$ github.com/hashicorp/consul/test/integration/consul-container/test/upgrade -v -follow-log=false -latest-version 1.13.2 -target-version local

      # go test -timeout 999s -tags consulent -run ^TestPeering_UpgradeToTarget_fromLatest$ github.com/hashicorp/consul/test/integration/consul-container/test/upgrade -v -follow-log=false -latest-version local

      # go test -timeout 999s -tags consulent -run ^TestAPI_HealthChecks$ github.com/hashicorp/consul/test/integration/consul-container/test/upgrade/from_unit_test -v -follow-log=false -latest-version 1.14

      # go test -timeout 999s -tags consulent -run ^TestACL_NodeToken$ github.com/hashicorp/consul/test/integration/consul-container/test/upgrade -v -follow-log=false -latest-version 1.14

      # go test -timeout 999s -tags consulent -run ^TestBasic$ github.com/hashicorp/consul/test/integration/consul-container/test/upgrade/basic -v -follow-log=false -latest-version 1.14
      go test -timeout 999s -tags consulent -run ^TestMixedServersMajorityTargetGAClient$ github.com/hashicorp/consul/test/integration/consul-container/test/upgrade/basic -v -follow-log=false -latest-version 1.14 --latest-image docker.mirror.hashicorp.services/hashicorp/consul-enterprise

      # go test -timeout 999s -tags consulent -run ^TestTrafficManagement_ServiceResolver$ github.com/hashicorp/consul/test/integration/consul-container/test/upgrade/l7_traffic_management -v -follow-log=false -latest-version local

      # go test -timeout 999s -tags consulent -run ^TestPeering_Upgrade_ControlPlane_MGW$ github.com/hashicorp/consul/test/integration/consul-container/test/upgrade -v -follow-log=false -latest-version local

      # go test -timeout 999s -tags consulent -run ^TestLatestGAServersWithCurrentClients_PartitionCRUD$ github.com/hashicorp/consul/test/integration/consul-container/test/upgrade -v -follow-log=false -latest-version 1.14 -target-version local

      # go test -timeout 999s -tags consulent -run ^TestTargetServersWithLatestGAClients$ github.com/hashicorp/consul/test/integration/consul-container/test/healthcheck -v -follow-log=false -latest-version 1.14 -target-version local

      # go test -timeout 999s -tags consulent -run ^TestPartition_Discovery_Chain$ github.com/hashicorp/consul/test/integration/consul-container/test/upgrade -v -follow-log=false -latest-version 1.14 -target-version local

      # go test -timeout 999s -run ^TestBadauthz_UpgradeToTarget_fromLatest$ github.com/hashicorp/consul/test/integration/consul-container/test/upgrade -v -follow-log=false -latest-version 1.14.1

      # go test -timeout 999s -run ^TestPeering_RotateServerAndCAThenFail_$ github.com/hashicorp/consul/test/integration/consul-container/test/peering -v -follow-log=false -latest-version 1.14.1

      # go test -timeout 999s -run ^TestGrpc_UpgradeToTarget_fromLatest$ github.com/hashicorp/consul/test/integration/consul-container/test/upgrade -v -follow-log=false -latest-version 1.14.1

      # go test -timeout 999s -run ^TestTrafficManagement_SetupServerAndClientWithSubsets$ github.com/hashicorp/consul/test/integration/consul-container/test/upgrade/l7_traffic_management -v -follow-log=false

      # go test -timeout 999s -run ^TestPeering_Upgrade_ControlPlane_MGW$ github.com/hashicorp/consul/test/integration/consul-container/test/upgrade -v -follow-log=false -latest-version 1.14.1

      if [ $? -eq 0 ]; then
            echo "it worked"
            go clean -testcache
            sleep 5
      else
            echo "it failed $i run"
            exit 1
      fi

      echo "===> complete $i run"
done

# go test -timeout 999s -run ^TestMixedServersMajorityLatestGAClient$ \
#       github.com/hashicorp/consul/test/integration/consul-container/test/upgrade -v --target-version local \
#       --latest-version latest

# go test -timeout 999s  -run ^TestPeering_UpgradeToTarget_fromLatest$ github.com/hashicorp/consul/test/integration/consul-container/test/upgrade -v  -latest-version 1.14.1  2>&1 | tee -a outfile
