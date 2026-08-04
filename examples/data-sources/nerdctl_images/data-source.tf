# All images on the host.
data "nerdctl_images" "all" {}

# Images matching a reference pattern.
data "nerdctl_images" "nginx" {
  filter {
    name   = "reference"
    values = ["nginx:*"]
  }
}

output "nginx_digests" {
  value = [for i in data.nerdctl_images.nginx.images : i.repo_digest]
}
