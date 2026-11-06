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
  description = "Scaleway region containing the instance."
  default     = "fr-par"
}

variable "zone" {
  type        = string
  description = "Scaleway zone containing the instance."
  default     = "fr-par-1"
}

variable "admin_cidr" {
  type        = string
  description = "CIDR allowed to connect to SSH (port 22). Use your public IP with a /32."

  validation {
    condition     = can(cidrhost(var.admin_cidr, 0))
    error_message = "admin_cidr must be a valid IPv4 or IPv6 CIDR."
  }
}

variable "ssh_public_key_path" {
  type        = string
  description = "Absolute path to the SSH public key uploaded to Scaleway."
}

variable "instance_type" {
  type        = string
  description = "Scaleway Instance type."
  default     = "DEV1-M"
}

variable "root_volume_size_gb" {
  type        = number
  description = "Root volume size in GiB."
  default     = 20

  validation {
    condition     = var.root_volume_size_gb >= 10
    error_message = "root_volume_size_gb must be at least 10 GiB."
  }
}