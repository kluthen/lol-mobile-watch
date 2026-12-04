# One VM, directly on the Internet through its reserved public IP (no gateway to declare).
# cloud-init sets everything up at first boot (cloud-init.tf). It all runs in Docker Compose:
#   caddy    : HTTPS on 443 (web app, /api/* → api, /mtx/* → mediamtx), ACME on 80
#   api      : relay API (mobile app, web app, Windows agents)
#   mediamtx : WHIP publish (agents, bearer token) and WHEP read (mobiles) behind Caddy,
#              WebRTC media directly on 8189 UDP/TCP
# No private network yet: add a scaleway_vpc_private_network when the managed database comes.

locals {
  # Ports open to everyone. SSH (22) is added per admin CIDR below.
  public_ports = [
    { port = 80, protocol = "TCP" },   # HTTP: ACME challenge and redirect to HTTPS
    { port = 443, protocol = "TCP" },  # HTTPS: web app, API, WHIP (token), WHEP
    { port = 8189, protocol = "UDP" }, # WebRTC media
    { port = 8189, protocol = "TCP" }, # WebRTC media, TCP fallback
  ]
}

# One key per person: Scaleway installs every project key on the VM at first boot.
resource "scaleway_iam_ssh_key" "team" {
  for_each   = var.ssh_public_keys
  name       = "${var.team_id}-${each.key}"
  public_key = each.value
}

# Reserved public IP: it survives the VM being recreated, so DNS keeps pointing right.
resource "scaleway_instance_ip" "public" {}

resource "scaleway_instance_security_group" "sg" {
  name                    = "${var.team_id}-sg"
  inbound_default_policy  = "drop"
  outbound_default_policy = "accept"
  stateful                = true

  dynamic "inbound_rule" {
    for_each = var.admin_cidrs
    content {
      action   = "accept"
      port     = 22
      protocol = "TCP"
      ip_range = inbound_rule.value
    }
  }

  dynamic "inbound_rule" {
    for_each = local.public_ports
    content {
      action   = "accept"
      port     = inbound_rule.value.port
      protocol = inbound_rule.value.protocol
    }
  }
}

resource "scaleway_instance_server" "vm" {
  name              = var.team_id
  type              = var.instance_type
  image             = "ubuntu_noble"
  ip_id             = scaleway_instance_ip.public.id
  security_group_id = scaleway_instance_security_group.sg.id
  tags              = [var.team_id]

  root_volume {
    volume_type           = "sbs_volume"
    size_in_gb            = var.root_volume_size_gb
    sbs_iops              = 5000
    delete_on_termination = true
  }

  # The whole application, secrets included (cloud-init.tf).
  user_data = {
    cloud-init = local.cloud_init
  }

  lifecycle {
    replace_triggered_by = [terraform_data.cloud_init]
  }

  depends_on = [scaleway_iam_ssh_key.team, scaleway_iam_policy.registry_pull]
}

# Only when the zone is hosted in Scaleway Domains & DNS.
resource "scaleway_domain_record" "vm" {
  count = var.dns_zone == "" ? 0 : 1

  dns_zone = var.dns_zone
  name     = var.dns_name
  type     = "A"
  data     = scaleway_instance_ip.public.address
  ttl      = 300
}
