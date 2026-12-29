#!/bin/sh
# Creates one user and one database per service. PostgreSQL runs this only once,
# when the data volume is empty.
set -eu

create_database() {
	psql -v ON_ERROR_STOP=1 -v name="$1" -v password="$2" \
		--username "$POSTGRES_USER" --dbname "$POSTGRES_DB" <<-'SQL'
		CREATE USER :"name" PASSWORD :'password';
		CREATE DATABASE :"name" OWNER :"name";
		REVOKE CONNECT, TEMPORARY ON DATABASE :"name" FROM PUBLIC;
	SQL
}

create_database composer "$COMPOSER_DB_PASSWORD"
create_database delivery "$DELIVERY_DB_PASSWORD"
create_database tracking "$TRACKING_DB_PASSWORD"

# By default every user may also connect to the built-in databases.
psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname "$POSTGRES_DB" <<-'SQL'
	REVOKE CONNECT ON DATABASE postgres, template1 FROM PUBLIC;
SQL
