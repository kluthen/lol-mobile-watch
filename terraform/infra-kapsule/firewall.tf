# Kapsule's default security group drops everything inbound. These are the ports the
# viewers and the agents need on the workers; everything else stays closed.
resource "scaleway_instance_security_group" "workers" {
  name                    = "sg-${var.equipe}-workers"
  inbound_default_policy  = "drop"
  outbound_default_policy = "accept"
  stateful                = true

  dynamic "inbound_rule" {
    for_each = [
      { port = 30080, protocol = "TCP" }, # web app and API
      { port = 30030, protocol = "TCP" }, # Grafana
      { port = 8889, protocol = "TCP" },  # WHIP / WHEP signalling
      { port = 8189, protocol = "UDP" },  # WebRTC media
      { port = 8189, protocol = "TCP" },  # WebRTC media, TCP fallback
    ]
    content {
      action   = "accept"
      port     = inbound_rule.value.port
      protocol = inbound_rule.value.protocol
    }
  }
}
