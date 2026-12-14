# Managed PostgreSQL shared by the API replicas (relay sessions and agents).
# Private network only: no public endpoint.
resource "random_password" "db" {
  length           = 32
  min_lower        = 1
  min_upper        = 1
  min_numeric      = 1
  min_special      = 1
  override_special = "-_"
}

resource "scaleway_rdb_instance" "lol" {
  name           = "db-${var.equipe}"
  node_type      = var.db_node_type
  engine         = "PostgreSQL-16"
  is_ha_cluster  = false
  disable_backup = true # only short-lived sessions
  user_name      = "lmw"
  password       = random_password.db.result

  private_network {
    pn_id       = scaleway_vpc_private_network.tp.id
    enable_ipam = true
  }
}

resource "scaleway_rdb_database" "lol" {
  instance_id = scaleway_rdb_instance.lol.id
  name        = "lmw"
}

resource "scaleway_rdb_privilege" "lol" {
  instance_id   = scaleway_rdb_instance.lol.id
  database_name = scaleway_rdb_database.lol.name
  user_name     = scaleway_rdb_instance.lol.user_name
  permission    = "all"
}
