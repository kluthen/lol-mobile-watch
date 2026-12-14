output "cluster_id" {
  value = scaleway_k8s_cluster.lol.id
}

# ./tf.sh output -raw kubeconfig > ../../kubeconfig
output "kubeconfig" {
  value      = scaleway_k8s_cluster.lol.kubeconfig[0].config_file
  sensitive  = true
  depends_on = [scaleway_k8s_pool.workers]
}

# Goes into the API's Kubernetes Secret.
output "database_url" {
  value = format("postgres://%s:%s@%s:%d/%s?sslmode=require",
    scaleway_rdb_instance.lol.user_name,
    random_password.db.result,
    scaleway_rdb_instance.lol.private_network[0].ip,
    scaleway_rdb_instance.lol.private_network[0].port,
    scaleway_rdb_database.lol.name,
  )
  sensitive = true
}
