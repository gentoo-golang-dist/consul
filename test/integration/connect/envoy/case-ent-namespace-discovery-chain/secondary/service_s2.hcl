services {
  name = "s2"
  port = 8181
  meta {
    version = "v1"
  }
  connect { sidecar_service {} }
  namespace = "bar"
}