schema = 1
target_repository = "consul-enterprise"
active_versions {
  version "1.18" {
    ce_active = true
    lts       = true
  }
  version "1.17" {}
  version "1.16" {}
  version "1.15" {
    lts = true
  }
}
