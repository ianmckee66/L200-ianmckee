terraform {
  required_version = ">= 1.6.0"
  required_providers {
    google = {
      source  = "hashicorp/google"
      version = ">= 6.0.0"
    }
  }
}

provider "google" {
  project = var.project_id
  region  = var.region
}

locals {
  required_apis = [
    "aiplatform.googleapis.com",
    "artifactregistry.googleapis.com",
    "cloudtrace.googleapis.com",
    "dlp.googleapis.com",
    "firestore.googleapis.com",
    "iap.googleapis.com",
    "logging.googleapis.com",
    "run.googleapis.com",
    "secretmanager.googleapis.com",
    "storage.googleapis.com",
  ]
}

resource "google_project_service" "apis" {
  for_each           = toset(local.required_apis)
  service            = each.value
  disable_on_destroy = false
}

# Least-privilege runtime service account (Workload Identity for Vertex AI, Firestore, GCS, DLP, Secret Manager, Trace).
resource "google_service_account" "culturecraft_runner" {
  account_id   = "culturecraft-runner"
  display_name = "CultureCraft ADK-Go Agent Runner"
  depends_on   = [google_project_service.apis]
}

locals {
  runner_roles = [
    "roles/aiplatform.user",
    "roles/cloudtrace.agent",
    "roles/datastore.user",
    "roles/dlp.user",
    "roles/logging.logWriter",
    "roles/secretmanager.secretAccessor",
    "roles/storage.objectViewer",
  ]
}

resource "google_project_iam_member" "runner_iam" {
  for_each = toset(local.runner_roles)
  project  = var.project_id
  role     = each.value
  member   = "serviceAccount:${google_service_account.culturecraft_runner.email}"
}

# Shared GCS bucket hosting office_budgets.csv (defaults to $500/office).
resource "google_storage_bucket" "budgets" {
  name                        = "${var.project_id}-culturecraft-budgets"
  location                    = var.region
  uniform_bucket_level_access = true
  force_destroy               = true
  depends_on                  = [google_project_service.apis]
}

resource "google_storage_bucket_object" "office_budgets_csv" {
  name   = "office_budgets.csv"
  bucket = google_storage_bucket.budgets.name
  source = "${path.module}/../data/office_budgets.csv"
}

# Firestore Native database for persistent sessions, bookings, and office memories.
resource "google_firestore_database" "default" {
  name        = "(default)"
  location_id = var.region
  type        = "FIRESTORE_NATIVE"
  depends_on  = [google_project_service.apis]
}

# Artifact Registry repository for CultureCraft container images.
resource "google_artifact_registry_repository" "culturecraft" {
  location      = var.region
  repository_id = "culturecraft"
  format        = "DOCKER"
  depends_on    = [google_project_service.apis]
}

# Cloud Run v2 service with Vertex AI Workload Identity & Secret Manager integration.
resource "google_cloud_run_v2_service" "culturecraft" {
  name       = "culturecraft"
  location   = var.region
  ingress    = "INGRESS_TRAFFIC_INTERNAL_LOAD_BALANCER"
  depends_on = [google_project_service.apis]

  template {
    service_account = google_service_account.culturecraft_runner.email

    containers {
      image = var.container_image

      env {
        name  = "GOOGLE_CLOUD_PROJECT"
        value = var.project_id
      }
      env {
        name  = "GOOGLE_CLOUD_LOCATION"
        value = var.region
      }
      env {
        name  = "GOOGLE_GENAI_USE_VERTEXAI"
        value = "true"
      }
      env {
        name  = "STORAGE_MODE"
        value = "gcp"
      }
      env {
        name  = "PRIVACY_MODE"
        value = "gcp"
      }
      env {
        name  = "AUTH_MODE"
        value = "iap"
      }
      env {
        name  = "ENABLE_CLOUD_TRACE"
        value = "true"
      }
      env {
        name  = "BUDGET_GCS_BUCKET"
        value = google_storage_bucket.budgets.name
      }
      env {
        name  = "BUDGET_GCS_OBJECT"
        value = google_storage_bucket_object.office_budgets_csv.name
      }
      env {
        name  = "IAP_AUDIENCE_SECRET_NAME"
        value = google_secret_manager_secret.iap_jwt_audience.secret_id
      }
    }
  }
}
