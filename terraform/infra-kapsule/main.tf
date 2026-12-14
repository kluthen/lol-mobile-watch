resource "scaleway_vpc_private_network" "tp" {
  name = "pn-${var.equipe}"
}

# Kapsule only, never Kosmos (type "multicloud").
resource "scaleway_k8s_cluster" "lol" {
  name                        = "lol-${var.equipe}"
  type                        = "kapsule"
  cni                         = "cilium"
  version                     = var.version_k8s
  private_network_id          = scaleway_vpc_private_network.tp.id
  delete_additional_resources = false
}

resource "scaleway_k8s_pool" "workers" {
  cluster_id        = scaleway_k8s_cluster.lol.id
  name              = "workers"
  node_type         = "DEV1-M"
  size              = var.node_count
  autoscaling       = false
  security_group_id = scaleway_instance_security_group.workers.id
  # Local disk: our key has no Block Storage rights.
  root_volume_type       = "l_ssd"
  root_volume_size_in_gb = 40
}
