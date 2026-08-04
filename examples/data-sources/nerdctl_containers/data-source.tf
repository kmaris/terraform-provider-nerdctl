# All containers, including stopped ones.
data "nerdctl_containers" "all" {}

# Running containers carrying a specific label.
data "nerdctl_containers" "web" {
  filter {
    name   = "label"
    values = ["tier=web"]
  }
  filter {
    name   = "status"
    values = ["running"]
  }
}

output "web_endpoints" {
  value = [
    for c in data.nerdctl_containers.web.containers :
    "${c.name}: ${c.image}"
  ]
}
