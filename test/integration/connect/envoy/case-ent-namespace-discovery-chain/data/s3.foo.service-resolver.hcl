kind = "service-resolver"
name = "s3"
namespace = "foo"

subsets = {
   v1 = {
      filter = "Service.Meta.version == v1"
   }
   
   v2 = {
      filter = "Service.Meta.version == v2"
   }
   
   alt = {
      filter = "Service.Meta.version == alt"
   }
}