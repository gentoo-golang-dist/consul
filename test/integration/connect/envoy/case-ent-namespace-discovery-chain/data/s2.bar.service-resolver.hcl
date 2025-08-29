kind = "service-resolver"
name = "s2"
namespace = "bar"

subsets = {
   default = {
      filter = "Service.Meta.version == v1"
   }
}

redirect {
   datacenter = "secondary"
}