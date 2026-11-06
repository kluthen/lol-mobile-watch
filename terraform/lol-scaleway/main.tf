resource "scaleway_iam_ssh_key" "team" {
  name       = "${var.team_id}-key"
  public_key = file(var.ssh_public_key_path)
}

resource "scaleway_instance_ip" "relay" {}

resource "scaleway_instance_security_group" "sg" {
  name                    = "${var.team_id}-sg"
  inbound_default_policy  = "drop"
  outbound_default_policy = "accept"

  inbound_rule {
    action   = "accept"
    port     = 22
    protocol = "TCP"
    ip_range = var.admin_cidr
  }
  inbound_rule {
    action = "accept"
    port   = 80
    protocol = "TCP"
  }
  inbound_rule {
    action = "accept"
    port   = 8889
    protocol = "TCP"
  }
  inbound_rule {
    action   = "accept"
    port     = 8189
    protocol = "UDP"
  }
  inbound_rule {
    action   = "accept"
    port     = 8189
    protocol = "TCP"
  }
}

resource "scaleway_instance_server" "vm" {
  name              = "${var.team_id}-lol"
  type              = var.instance_type
  image             = "ubuntu_noble"
  ip_id             = scaleway_instance_ip.relay.id
  security_group_id = scaleway_instance_security_group.sg.id

  root_volume {
    volume_type           = "sbs_volume"
    size_in_gb            = var.root_volume_size_gb
    sbs_iops              = 5000
    delete_on_termination = true
  }

  user_data = {
    cloud-init = file("${path.module}/cloud-init.yaml")
  }

  depends_on = [scaleway_iam_ssh_key.team]
}