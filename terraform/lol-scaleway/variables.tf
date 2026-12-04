variable "team_id" {
  type        = string
  description = "Prefix used for Scaleway resource names."

  validation {
    condition     = can(regex("^[a-z0-9][a-z0-9-]{1,30}$", var.team_id))
    error_message = "team_id must contain 2 to 31 lowercase letters, digits, or hyphens."
  }
}

variable "region" {
  type        = string
  description = "Scaleway region containing the instances."
  default     = "fr-par"
}

variable "zone" {
  type        = string
  description = "Scaleway zone containing the instances."
  default     = "fr-par-1"
}

variable "admin_cidrs" {
  type        = list(string)
  description = "CIDRs allowed to reach SSH (port 22) on the VM: each admin's public IP with /32."

  validation {
    condition     = length(var.admin_cidrs) > 0 && alltrue([for c in var.admin_cidrs : can(cidrhost(c, 0)) && c != "0.0.0.0/0"])
    error_message = "admin_cidrs must hold at least one valid CIDR, and never 0.0.0.0/0."
  }
}

variable "ssh_public_keys" {
  type        = map(string)
  description = "One SSH public key per person ({ name = \"ssh-ed25519 AAAA...\" }). Never share a private key."

  validation {
    condition     = length(var.ssh_public_keys) > 0
    error_message = "Give at least one SSH public key."
  }
}

variable "instance_type" {
  type        = string
  description = "Instance type of the VM (API + MediaMTX + Caddy; WebRTC relay needs bandwidth and CPU)."
  default     = "DEV1-M"
}

variable "root_volume_size_gb" {
  type        = number
  description = "Root volume size in GiB, for each VM."
  default     = 20

  validation {
    condition     = var.root_volume_size_gb >= 10
    error_message = "root_volume_size_gb must be at least 10 GiB."
  }
}

variable "dns_zone" {
  type        = string
  description = "DNS zone hosted in Scaleway Domains & DNS (e.g. \"lol.example.com\"). Empty: no record is created, point your DNS at the output IPs by hand."
  default     = ""
}

variable "dns_name" {
  type        = string
  description = "Record name of the VM inside dns_zone."
  default     = "lol"
}

variable "registry_namespace" {
  type        = string
  description = "Name of the existing Scaleway container registry namespace (not created here)."
  default     = "lol-watch-bastien-gabien-clement"
}

variable "site_domain" {
  type        = string
  description = "Public name of the site (e.g. \"lol.upsilon-hub.com\"). Its A record must point to public_ip: Caddy gets the certificate through it."
}

variable "image_tag" {
  type        = string
  description = "Tag of lmw-api and lmw-web in the registry (git short sha, pushed beforehand). Changing it re-creates the VM."
}

variable "riot_api_key" {
  type        = string
  description = "Riot API key. Pass it from the environment: export TF_VAR_riot_api_key=\"$RIOT_API\". Changing it re-creates the VM."
  sensitive   = true
}
