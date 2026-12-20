# Identity-Aware Proxy (IAP) access policy for Cloud Run.
# Populate var.iap_allowed_members in a gitignored terraform/terraform.tfvars file
# (e.g., ["user:your-name@yourdomain.com"]) — NEVER commit real emails to a public repo.

resource "google_iap_web_cloud_run_service_iam_member" "authorized_users" {
  for_each               = toset(var.iap_allowed_members)
  project                = var.project_id
  location               = var.region
  cloud_run_service_name = google_cloud_run_v2_service.culturecraft.name
  role                   = "roles/iap.httpsResourceAccessor"
  member                 = each.value
}
