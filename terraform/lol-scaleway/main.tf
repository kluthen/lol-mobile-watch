# Two VMs, each directly on the Internet through its own public IP (no gateway to declare):
#   api : relay API behind Caddy (HTTPS). Mobile app and Windows agents come in on 443.
#   mtx : MediaMTX behind Caddy (HTTPS signalling: WHIP publish by agents with a bearer
#         token, WHEP read by mobiles) + WebRTC media on 8189 UDP/TCP.
# The two VMs never talk to each other, so there is no private network yet: add a
# scaleway_vpc_private_network with the API and the managed database when the database comes.

locals {
  # Ports open to everyone on each VM. SSH (22) is added per admin CIDR below.
  public_ports = {
    api = [
      { port = 80, protocol = "TCP" },  # HTTP: ACME challenge and redirect to HTTPS
      { port = 443, protocol = "TCP" }, # HTTPS: mobile app, web app, agents
    ]
    mtx = [
      { port = 80, protocol = "TCP" },   # HTTP: ACME challenge and redirect to HTTPS
      { port = 443, protocol = "TCP" },  # HTTPS: WHIP (agents, token) and WHEP (mobiles)
      { port = 8189, protocol = "UDP" }, # WebRTC media
      { port = 8189, protocol = "TCP" }, # WebRTC media, TCP fallback
    ]
  }

  roles = toset(["api", "mtx"])

  instance_type = {
    api = var.api_instance_type
    mtx = var.mtx_instance_type
  }

  dns_name = {
    api = var.dns_api_name
    mtx = var.dns_mtx_name
  }
}

# One key per person: Scaleway installs every project key on the VMs at first boot.
resource "scaleway_iam_ssh_key" "team" {
  for_each   = var.ssh_public_keys
  name       = "${var.team_id}-${each.key}"
  public_key = each.value
}

# Reserved public IPs: they survive a VM being recreated, so DNS keeps pointing right.
resource "scaleway_instance_ip" "public" {
  for_each = local.roles
}

resource "scaleway_instance_security_group" "sg" {
  for_each = local.roles

  name                    = "${var.team_id}-${each.key}-sg"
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
    for_each = local.public_ports[each.key]
    content {
      action   = "accept"
      port     = inbound_rule.value.port
      protocol = inbound_rule.value.protocol
    }
  }
}

resource "scaleway_instance_server" "vm" {
  for_each = local.roles

  name              = "${var.team_id}-${each.key}"
  type              = local.instance_type[each.key]
  image             = "ubuntu_noble"
  ip_id             = scaleway_instance_ip.public[each.key].id
  security_group_id = scaleway_instance_security_group.sg[each.key].id
  tags              = [var.team_id, each.key]

  root_volume {
    volume_type           = "sbs_volume"
    size_in_gb            = var.root_volume_size_gb
    sbs_iops              = 5000
    delete_on_termination = true
  }

  # Machine preparation only (Docker, folders, kernel settings). No application, no secret:
  # user_data is readable from the VM metadata and stored in the Terraform state.
  user_data = {
    cloud-init = file("${path.module}/cloud-init-${each.key}.yaml")
  }

  depends_on = [scaleway_iam_ssh_key.team]
}

# Only when the zone is hosted in Scaleway Domains & DNS.
resource "scaleway_domain_record" "vm" {
  for_each = var.dns_zone == "" ? toset([]) : local.roles

  dns_zone = var.dns_zone
  name     = local.dns_name[each.key]
  type     = "A"
  data     = scaleway_instance_ip.public[each.key].address
  ttl      = 300
}
