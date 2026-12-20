output "cloud_run_url" {
  description = "URL of the deployed CultureCraft Cloud Run service"
  value       = google_cloud_run_v2_service.culturecraft.uri
}

output "budget_bucket_name" {
  description = "GCS bucket storing the shared office_budgets.csv sheet"
  value       = google_storage_bucket.budgets.name
}

output "service_account_email" {
  description = "Least-privilege runtime Service Account email"
  value       = google_service_account.culturecraft_runner.email
}
