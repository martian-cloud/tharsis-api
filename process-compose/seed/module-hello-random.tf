terraform {
  required_providers {
    random = {
      source  = "hashicorp/random"
      version = "~> 3.0"
    }
  }
}

# --- Variables ---

variable "name" {
  type        = string
  description = "Base name for all resources."
}

variable "environment" {
  type        = string
  description = "Deployment environment (e.g. dev, staging, prod)."
  default     = "review"
}

variable "region" {
  type        = string
  description = "AWS region."
  default     = "us-east-2"
}

variable "instance_count" {
  type        = number
  description = "Number of application instances."
  default     = 2
}

variable "enable_monitoring" {
  type        = bool
  description = "Whether to enable enhanced monitoring."
  default     = false
}

variable "tags" {
  type        = map(string)
  description = "Additional tags to apply to all resources."
  default     = {}
}

variable "allowed_cidrs" {
  type        = list(string)
  description = "CIDR blocks allowed to reach the service."
  default     = ["10.0.0.0/8"]
}

# --- Locals ---

locals {
  prefix = "${var.name}-${var.environment}"

  common_tags = merge(var.tags, {
    Name        = local.prefix
    Environment = var.environment
    Region      = var.region
    ManagedBy   = "tharsis"
  })
}

# --- Resources ---

resource "random_id" "cluster" {
  byte_length = 6
  keepers = {
    prefix = local.prefix
  }
}

resource "random_id" "db" {
  byte_length = 4
  keepers = {
    prefix = local.prefix
  }
}

resource "random_string" "db_password" {
  length           = 32
  special          = true
  override_special = "!#$%&*()-_=+[]{}<>:?"
}

resource "random_integer" "http_port" {
  min = 8000
  max = 8999
  keepers = {
    prefix = local.prefix
  }
}

resource "random_integer" "grpc_port" {
  min = 50000
  max = 50999
  keepers = {
    prefix = local.prefix
  }
}

resource "random_pet" "instance" {
  count  = var.instance_count
  length = 2
  keepers = {
    prefix = local.prefix
    index  = count.index
  }
}

resource "random_uuid" "trace_id" {}

# --- Outputs ---

output "cluster_id" {
  value       = random_id.cluster.hex
  description = "Unique identifier for the cluster."
}

output "cluster_name" {
  value       = "${local.prefix}-${random_id.cluster.hex}"
  description = "Full name of the cluster."
}

output "db_id" {
  value       = random_id.db.hex
  description = "Unique identifier for the database instance."
}

output "db_endpoint" {
  value       = "${local.prefix}-db-${random_id.db.hex}.${var.region}.rds.amazonaws.com"
  description = "Database connection endpoint."
}

output "db_password" {
  value       = random_string.db_password.result
  description = "Generated database password."
  sensitive   = true
}

output "http_port" {
  value       = random_integer.http_port.result
  description = "HTTP port assigned to the service."
}

output "grpc_port" {
  value       = random_integer.grpc_port.result
  description = "gRPC port assigned to the service."
}

output "instance_names" {
  value       = [for p in random_pet.instance : "${local.prefix}-${p.id}"]
  description = "Names of all provisioned instances."
}

output "trace_id" {
  value       = random_uuid.trace_id.result
  description = "Trace ID for deployment correlation."
}

output "tags" {
  value       = local.common_tags
  description = "Tags applied to all resources in this module."
}
