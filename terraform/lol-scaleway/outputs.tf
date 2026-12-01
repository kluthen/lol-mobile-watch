locals {
  hostname = {
    for role in local.roles : role => (
      var.dns_zone == "" ? scaleway_instance_ip.public[role].address : "${local.dns_name[role]}.${var.dns_zone}"
    )
  }
}

output "api_public_ip" {
  value = scaleway_instance_ip.public["api"].address
}

output "mtx_public_ip" {
  description = "Also goes in mediamtx.yml as webrtcAdditionalHosts."
  value       = scaleway_instance_ip.public["mtx"].address
}

output "api_url" {
  value = "https://${local.hostname["api"]}"
}

output "mtx_whip_url" {
  description = "Agent mediamtx_url: publish at <url>/<path>/whip with the agent bearer token."
  value       = "https://${local.hostname["mtx"]}"
}

output "ssh" {
  value = { for role in local.roles : role => "ssh root@${scaleway_instance_ip.public[role].address}" }
}
