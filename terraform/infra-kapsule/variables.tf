variable "equipe" {
  type        = string
  description = "Team name, suffix of the Scaleway resource names."

  validation {
    condition     = can(regex("^[a-z0-9][a-z0-9-]{1,30}$", var.equipe))
    error_message = "equipe must contain 2 to 31 lowercase letters, digits, or hyphens."
  }
}

variable "version_k8s" {
  type        = string
  description = "Kubernetes version offered by Kapsule."
  default     = "1.37.4"
}

variable "region" {
  type    = string
  default = "fr-par"
}

variable "zone" {
  type    = string
  default = "fr-par-1"
}

variable "node_count" {
  type        = number
  description = "Workers in the pool (fixed, no autoscaling). One relay per worker: 2 MediaMTX need 2."
  default     = 1

  validation {
    condition     = var.node_count >= 1 && var.node_count <= 3
    error_message = "node_count must be between 1 and 3."
  }
}

variable "db_node_type" {
  type    = string
  default = "DB-DEV-S"
}
