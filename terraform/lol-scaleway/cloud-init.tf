# First-boot setup: cloud-init installs Docker, writes compose.yaml and mediamtx.yml (straight from
# deploy/scaleway/) and .env to /opt/lol and pulls the public images (caddy, mediamtx). It starts
# nothing: our images (lmw-api, lmw-web) never go through a registry (our accounts cannot create
# the IAM key a VM would pull with); deploy/scaleway/send-images.sh builds them, streams them over
# SSH and runs `docker compose up -d`. Docker restarts the containers after a reboot.
# Changing anything here (an SSH key, a deploy file) re-creates the VM; the reserved IP, hence DNS,
# stays. A new image version does not, nor a new Riot key: deploy/scaleway/send-riot-key.sh adds
# RIOT_API to /opt/lol/.env over SSH.
#
# The secrets in user_data (MediaMTX publish password, agents' token) also
# live in the Terraform state (local, gitignored) and in the VM's metadata. Scaleway serves
# user_data only to privileged source ports, which Docker lets containers use: an iptables rule
# drops container traffic to the metadata service (until the next reboot).

resource "random_password" "mtx_publish" {
  length  = 32
  special = false
}

# Shared secret of the Windows agents on the relay API (agent config: central_token).
resource "random_password" "agent_token" {
  length  = 40
  special = false
}

locals {
  deploy_dir = "${path.module}/../../deploy/scaleway"

  dotenv = {
    SITE_ADDRESS = var.site_domain
    PUBLIC_IP    = scaleway_instance_ip.public.address

    MTX_PUBLISH_PASS = random_password.mtx_publish.result
    AGENT_TOKEN      = random_password.agent_token.result
  }

  cloud_config = {
    package_update = true
    packages       = ["docker.io", "docker-compose-v2"]

    write_files = [
      # Admins' SSH keys for root. Our accounts cannot create IAM SSH keys, so they come here, in
      # a file of their own that Scaleway's key sync (authorized_keys) never rewrites.
      {
        path    = "/etc/ssh/sshd_config.d/10-lmw-keys.conf"
        content = "AuthorizedKeysFile .ssh/authorized_keys .ssh/lmw_keys\n"
      },
      {
        path        = "/root/.ssh/lmw_keys"
        permissions = "0600"
        content     = join("", [for name, key in var.ssh_public_keys : "${trimspace(key)} ${name}\n"])
      },
      # Larger UDP buffers for WebRTC media.
      {
        path    = "/etc/sysctl.d/90-webrtc.conf"
        content = "net.core.rmem_max = 7500000\nnet.core.wmem_max = 7500000\n"
      },
      { path = "/opt/lol/compose.yaml", content = file("${local.deploy_dir}/compose.yaml") },
      { path = "/opt/lol/mediamtx.yml", content = file("${local.deploy_dir}/mediamtx.yml") },
      {
        path        = "/opt/lol/.env"
        permissions = "0600"
        content     = join("", [for k, v in local.dotenv : "${k}=${v}\n"])
      },

    ]

    runcmd = [
      ["systemctl", "try-reload-or-restart", "ssh"],
      ["sysctl", "--system"],
      ["systemctl", "enable", "--now", "docker"],
      ["iptables", "-I", "DOCKER-USER", "-d", "169.254.42.42", "-j", "DROP"],
      ["sh", "-c", "cd /opt/lol && docker compose pull caddy mediamtx"],
    ]
  }

  cloud_init = "#cloud-config\n${yamlencode(local.cloud_config)}"
}

# Re-create the VM whenever the rendered cloud-init changes: cloud-init only runs on first boot.
resource "terraform_data" "cloud_init" {
  input = sha256(local.cloud_init)
}
