# Full first-boot setup: cloud-init installs Docker, writes the whole application to /opt/lol
# (compose.yaml, Caddyfile and mediamtx.yml straight from deploy/scaleway/, plus the generated
# .env, config.json and secrets) and starts it through the lmw.service unit, which retries until
# the images can be pulled. Nothing is deployed from an admin's machine: `terraform apply` is the
# deploy. Changing anything here (image_tag, the Riot key, a deploy file) re-creates the VM; the
# reserved IP, hence DNS, stays.
#
# Secrets in user_data (Riot key, MediaMTX publish password, read-only registry pull key) also
# live in the Terraform state (local, gitignored) and in the VM's metadata. Scaleway serves
# user_data only to privileged source ports; lmw.service also drops container traffic to it.

resource "random_password" "mtx_publish" {
  length  = 32
  special = false
}

locals {
  deploy_dir    = "${path.module}/../../deploy/scaleway"
  registry      = data.scaleway_registry_namespace.main.endpoint
  registry_host = split("/", local.registry)[0]

  cloud_config = {
    package_update = true
    packages       = ["ca-certificates", "curl", "docker.io", "docker-compose-v2"]

    write_files = [
      # Larger UDP buffers for WebRTC media.
      {
        path    = "/etc/sysctl.d/90-webrtc.conf"
        content = "net.core.rmem_max = 7500000\nnet.core.wmem_max = 7500000\n"
      },
      { path = "/opt/lol/compose.yaml", content = file("${local.deploy_dir}/compose.yaml") },
      { path = "/opt/lol/Caddyfile", content = file("${local.deploy_dir}/Caddyfile") },
      { path = "/opt/lol/mediamtx.yml", content = file("${local.deploy_dir}/mediamtx.yml") },
      { path = "/opt/lol/README.md", content = file("${local.deploy_dir}/README.md") },
      # Compose variables: no secret here.
      {
        path    = "/opt/lol/.env"
        content = "REGISTRY=${local.registry}\nTAG=${var.image_tag}\nSITE_ADDRESS=${var.site_domain}\nPUBLIC_IP=${scaleway_instance_ip.public.address}\n"
      },
      {
        path    = "/opt/lol/config.json"
        content = jsonencode({ mediamtx_url = "https://${var.site_domain}/mtx" })
      },
      # Secrets: one file per container, root only.
      {
        path        = "/opt/lol/api.env"
        permissions = "0600"
        content     = "RIOT_API=${var.riot_api_key}\n"
      },
      {
        path        = "/opt/lol/mediamtx.env"
        permissions = "0600"
        content     = "MTX_AUTHINTERNALUSERS_0_PASS=${random_password.mtx_publish.result}\n"
      },
      # Read-only registry login (IAM application below), as a Docker credentials file.
      {
        path        = "/root/.docker/config.json"
        permissions = "0600"
        content = jsonencode({
          auths = { (local.registry_host) = { auth = base64encode("nologin:${scaleway_iam_api_key.registry_pull.secret_key}") } }
        })
      },
      # Starts the stack once Docker is up; retries every 30 s until the images can be pulled
      # (pushed late, registry briefly unreachable). Containers restart on their own afterwards.
      {
        path    = "/etc/systemd/system/lmw.service"
        content = <<-UNIT
          [Unit]
          Description=lol-mobile-watch (docker compose in /opt/lol)
          Requires=docker.service
          After=docker.service network-online.target
          Wants=network-online.target

          [Service]
          Type=oneshot
          RemainAfterExit=yes
          WorkingDirectory=/opt/lol
          # docker reads the registry login from $HOME/.docker/config.json.
          Environment=HOME=/root
          # Containers must not reach the metadata service: user_data holds the secrets, and
          # Docker lets containers use ports < 1024, which is all Scaleway checks.
          ExecStartPre=/bin/sh -c 'iptables -C DOCKER-USER -d 169.254.42.42 -j DROP 2>/dev/null || iptables -I DOCKER-USER -d 169.254.42.42 -j DROP'
          ExecStart=/usr/bin/docker compose up -d --remove-orphans
          ExecStop=/usr/bin/docker compose down
          Restart=on-failure
          RestartSec=30

          [Install]
          WantedBy=multi-user.target
        UNIT
      },
    ]

    runcmd = [
      ["sysctl", "--system"],
      ["systemctl", "enable", "--now", "docker"],
      ["systemctl", "daemon-reload"],
      ["systemctl", "enable", "--now", "--no-block", "lmw.service"],
    ]
  }

  cloud_init = "#cloud-config\n${yamlencode(local.cloud_config)}"
}

# Re-create the VM whenever the rendered cloud-init changes: cloud-init only runs on first boot.
resource "terraform_data" "cloud_init" {
  input = sha256(local.cloud_init)
}
