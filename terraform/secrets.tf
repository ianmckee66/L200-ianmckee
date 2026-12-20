# Secret Manager secret containers (secret values are populated out-of-band, never in git).

resource "google_secret_manager_secret" "iap_jwt_audience" {
  secret_id  = "culturecraft-iap-jwt-audience"
  depends_on = [google_project_service.apis]

  replication {
    auto {}
  }
}

resource "google_secret_manager_secret" "gemini_api_key_fallback" {
  secret_id  = "culturecraft-gemini-api-key"
  depends_on = [google_project_service.apis]

  replication {
    auto {}
  }
}
