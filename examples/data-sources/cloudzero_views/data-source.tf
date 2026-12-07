data "cloudzero_views" "all" {}

output "view_names" {
  value = [for v in data.cloudzero_views.all.views : v.name]
}

# Every view's full configuration. Export it with `terraform output -json views`.
output "views" {
  value = data.cloudzero_views.all.views
}
