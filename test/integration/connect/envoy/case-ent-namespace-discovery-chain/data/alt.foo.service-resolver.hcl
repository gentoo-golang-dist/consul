kind = "service-resolver"
name = "alt"
namespace = "foo"

redirect {
   service = "s3"
   service_subset = "alt"
   namespace = "foo"
}