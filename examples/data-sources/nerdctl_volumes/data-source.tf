# All volumes.
data "nerdctl_volumes" "all" {}

# Volumes carrying a specific label.
data "nerdctl_volumes" "cache" {
  filter {
    name   = "label"
    values = ["role=cache"]
  }
}

output "cache_mountpoints" {
  value = [for v in data.nerdctl_volumes.cache.volumes : v.mountpoint]
}
