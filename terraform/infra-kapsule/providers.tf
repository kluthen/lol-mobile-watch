terraform {
  required_version = ">= 1.6"
  required_providers {
    scaleway = {
      source  = "scaleway/scaleway"
      version = "~> 2.0"
    }
    random = {
      source  = "hashicorp/random"
      version = "~> 3.6"
    }
  }
}

# Credentials and project: SCW_* from the repo's .env (tf.sh).
provider "scaleway" {
  region = var.region
  zone   = var.zone
}
