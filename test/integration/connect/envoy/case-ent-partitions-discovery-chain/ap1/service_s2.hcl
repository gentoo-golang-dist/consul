services {
  name = "s2"
  port = 8480
  connect {
    sidecar_service {}
  }
  partition = "ap1"
}