-- Local, disposable development credentials. Production must inject separate
-- secrets through the operator's secret manager. Never give these logins DDL.
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
CREATE ROLE estude_api LOGIN PASSWORD 'local_api_password' NOINHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS;
CREATE ROLE estude_worker LOGIN PASSWORD 'local_worker_password' NOINHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS;
CREATE ROLE estude_dispatcher LOGIN PASSWORD 'local_dispatcher_password' NOINHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS;
ALTER ROLE estude_api SET search_path = pg_catalog;
ALTER ROLE estude_worker SET search_path = pg_catalog;
ALTER ROLE estude_dispatcher SET search_path = pg_catalog;
ALTER ROLE estude_api SET statement_timeout = '10s';
ALTER ROLE estude_worker SET statement_timeout = '30s';
ALTER ROLE estude_dispatcher SET statement_timeout = '10s';

CREATE ROLE estude_control LOGIN PASSWORD 'local_control_password' NOINHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS;
ALTER ROLE estude_control SET search_path = pg_catalog;
ALTER ROLE estude_control SET statement_timeout = '10s';
