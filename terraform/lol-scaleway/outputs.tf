locals {
  # The certificate is for site_domain only: the bare IP would not serve HTTPS.
  hostname = var.site_domain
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


output "agent_token" {
  description = "Windows agents' central_token for the relay API (central_url = url): terraform output -raw agent_token."
  value       = random_password.agent_token.result
  sensitive   = true
}

output "mtx_publish_bearer" {
  description = "Agents' OBS Bearer token for WHIP (mediamtx_bearer): terraform output -raw mtx_publish_bearer."
  value       = "agent:${random_password.mtx_publish.result}"
  sensitive   = true
}
