variable "project_id" {
  description = "GCP Project ID for CultureCraft resources"
  type        = string
}

variable "region" {
  description = "GCP region for Cloud Run, Firestore, and GCS"
  type        = string
  default     = "us-central1"
}

variable "container_image" {
  description = "Container image URI for CultureCraft Cloud Run service"
  type        = string
  default     = "us-central1-docker.pkg.dev/PROJECT_ID/culturecraft/culturecraft:latest"
}

variable "iap_allowed_members" {
  description = "IAM members allowed to access CultureCraft through IAP (set in gitignored terraform.tfvars)"
  type        = list(string)
  default     = []
}
