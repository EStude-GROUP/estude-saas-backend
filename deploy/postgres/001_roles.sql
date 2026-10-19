-- Local, disposable development credentials. Production must inject separate
-- secrets through the operator's secret manager. Never give these logins DDL.
-- Compose supplies runtime passwords when initializing a new local volume.
-- Isolated fixtures without these variables retain their sample credentials.
\getenv api_password ESTUDE_API_DATABASE_PASSWORD
\if :{?api_password}
\else
\set api_password local_api_password
\endif
\getenv worker_password ESTUDE_WORKER_DATABASE_PASSWORD
\if :{?worker_password}
\else
\set worker_password local_worker_password
\endif
\getenv dispatcher_password ESTUDE_DISPATCHER_DATABASE_PASSWORD
\if :{?dispatcher_password}
\else
\set dispatcher_password local_dispatcher_password
\endif
\getenv control_password ESTUDE_CONTROL_DATABASE_PASSWORD
\if :{?control_password}
\else
\set control_password local_control_password
\endif
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
CREATE ROLE estude_api LOGIN PASSWORD :'api_password' NOINHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS;
CREATE ROLE estude_worker LOGIN PASSWORD :'worker_password' NOINHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS;
CREATE ROLE estude_dispatcher LOGIN PASSWORD :'dispatcher_password' NOINHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS;
ALTER ROLE estude_api SET search_path = pg_catalog;
ALTER ROLE estude_worker SET search_path = pg_catalog;
ALTER ROLE estude_dispatcher SET search_path = pg_catalog;
ALTER ROLE estude_api SET statement_timeout = '10s';
ALTER ROLE estude_worker SET statement_timeout = '30s';
ALTER ROLE estude_dispatcher SET statement_timeout = '10s';

CREATE ROLE estude_control LOGIN PASSWORD :'control_password' NOINHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS;
ALTER ROLE estude_control SET search_path = pg_catalog;
ALTER ROLE estude_control SET statement_timeout = '10s';
