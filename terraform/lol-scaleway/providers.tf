terraform {
  required_providers {
    scaleway = {
      source  = "scaleway/scaleway"
      version = "~> 2.0"
    }
  }
  required_version = ">= 1.6"
}

provider "scaleway" {
  region = var.region
  zone   = var.zone
}