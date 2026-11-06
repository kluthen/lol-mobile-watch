output "public_ip"          { value = scaleway_instance_ip.relay.address }
output "web_url"            { value = "http://${scaleway_instance_ip.relay.address}" }
output "mediamtx_base_url"  { value = "http://${scaleway_instance_ip.relay.address}:8889" }