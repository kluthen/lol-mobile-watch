# Private container registry, created outside this configuration (shared by the group): the images
# the VM pulls today and Kapsule will pull later.
#   rg.<region>.scw.cloud/<registry_namespace>/lmw-api:<git sha>
#   rg.<region>.scw.cloud/<registry_namespace>/lmw-web:<git sha>
# MediaMTX stays on its public Docker Hub image (bluenviron/mediamtx).
# Push: docker login rg.<region>.scw.cloud/<registry_namespace> -u nologin --password-stdin <<< "$SCW_SECRET_KEY"
data "scaleway_registry_namespace" "main" {
  name   = var.registry_namespace
  region = var.region
}

# Pull credential for the VM: an IAM application that can only read this project's registries.
# Its secret ends up in the Terraform state (local, gitignored) and, through deploy.sh, in the
# VM's /root/.docker/config.json. Never the personal key of an admin.
resource "scaleway_iam_application" "registry_pull" {
  name        = "${var.team_id}-registry-pull"
  description = "Read-only pull of ${var.team_id} images by the VM"
}

resource "scaleway_iam_policy" "registry_pull" {
  name           = "${var.team_id}-registry-pull"
  application_id = scaleway_iam_application.registry_pull.id

  rule {
    project_ids          = [data.scaleway_registry_namespace.main.project_id]
    permission_set_names = ["ContainerRegistryReadOnly"]
  }
}

resource "scaleway_iam_api_key" "registry_pull" {
  application_id = scaleway_iam_application.registry_pull.id
  description    = "docker login on the ${var.team_id} VM (deploy/scaleway/deploy.sh)"
}
