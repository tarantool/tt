"""Constants shared by the perf integration tests and conftest."""

APP_NAME = "perf_app"
INSTANCE = "replicaset-001-a"
TARGET = f"{APP_NAME}:{INSTANCE}"
CREDS = ["-u", "client", "-p", "secret"]
