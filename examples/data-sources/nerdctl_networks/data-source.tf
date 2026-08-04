# All CNI networks.
data "nerdctl_networks" "all" {}

# Networks carrying a specific label.
data "nerdctl_networks" "app" {
  filter {
    name   = "label"
    values = ["app=web"]
  }
}

output "app_subnets" {
  value = [for n in data.nerdctl_networks.app.networks : n.subnet]
}
