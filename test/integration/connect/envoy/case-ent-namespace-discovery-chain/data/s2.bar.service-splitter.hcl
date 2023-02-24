kind = "service-splitter"
name = "s2"
namespace = "bar"

splits = [
  {
    weight         = 100
    service_subset = "default"
  },
]