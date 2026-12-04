locals {
  hostname = var.dns_zone == "" ? scaleway_instance_ip.public.address : "${var.dns_name}.${var.dns_zone}"
}

output "public_ip" {
  description = "DNS A record target; also goes in mediamtx.yml as webrtcAdditionalHosts."
  value       = scaleway_instance_ip.public.address
}

output "url" {
  value = "https://${local.hostname}"
}

output "mtx_whip_url" {
  description = "Agent mediamtx_url: publish at <url>/<path>/whip with the agent bearer token."
  value       = "https://${local.hostname}/mtx"
}

output "ssh" {
  value = "ssh root@${scaleway_instance_ip.public.address}"
}

output "registry_endpoint" {
  description = "Image prefix: <endpoint>/lmw-api:<tag>, <endpoint>/lmw-web:<tag>."
  value       = data.scaleway_registry_namespace.main.endpoint
}

output "registry_pull_secret" {
  description = "Read-only registry secret for the VM's docker login (terraform output -raw registry_pull_secret)."
  value       = scaleway_iam_api_key.registry_pull.secret_key
  sensitive   = true
}

output "mtx_publish_bearer" {
  description = "Agents' OBS Bearer token for WHIP (mediamtx_bearer): terraform output -raw mtx_publish_bearer."
  value       = "agent:${random_password.mtx_publish.result}"
  sensitive   = true
}
