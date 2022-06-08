services {
  name = "s3"
  port = 8580
  connect {
    sidecar_service {}
  }
  partition = "ap1"
}