# Deprecated: use vkcs_backup_plan for DBaaS backups managed by Cloud Backup.
resource "vkcs_db_backup" "mysql_backup" {
  name    = "mssql-backup"
  dbms_id = vkcs_db_instance.mysql.id
}
