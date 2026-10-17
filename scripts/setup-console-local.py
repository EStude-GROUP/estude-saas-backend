#!/usr/bin/env python3
"""Bootstrap the local Compose control plane without printing credentials.

Never use this local-development helper against production. It uses the local
Compose PostgreSQL service and its disposable development owner credential.
"""
import os
from pathlib import Path
import secrets
import subprocess

ROOT = Path(__file__).resolve().parents[1]
os.chdir(ROOT)
credential_file = ROOT / '.env.platform-local'
base = ['docker', 'compose', '--profile', 'app', '--profile', 'control']
if not (ROOT / '.env').is_file():
    raise SystemExit('Configure backend .env with JWT_ACCESS_SECRET first.')

# Check before creating a file, so an existing operator is never silently reset.
existing = subprocess.run(base + ['exec', '-T', 'postgres', 'psql', '-U', 'estude_owner', '-d', 'estude_saas', '-Atc', "SELECT account_name FROM platform.operators WHERE account_name='saas.admin'"], capture_output=True, text=True)
if existing.returncode != 0:
    raise SystemExit('Start and migrate local PostgreSQL before setting up the console.')
if existing.stdout.strip() and not credential_file.exists():
    raise SystemExit('saas.admin exists; restore its credential file. No password was changed.')
if not credential_file.exists():
    with open(credential_file, 'x', opener=lambda p, flags: os.open(p, flags, 0o600)) as stream:
        stream.write('PLATFORM_JWT_SECRET=' + secrets.token_hex(32) + '\n')
        stream.write('PLATFORM_ADMIN_ACCOUNT=saas.admin\n')
        stream.write('BOOTSTRAP_OPERATOR_PASSWORD=SaaS-' + secrets.token_hex(12) + '!9\n')
os.chmod(credential_file, 0o600)
values = dict(line.split('=', 1) for line in credential_file.read_text().splitlines() if line and not line.startswith('#'))
if values.get('PLATFORM_ADMIN_ACCOUNT') != 'saas.admin' or len(values.get('PLATFORM_JWT_SECRET', '')) < 32 or not values.get('BOOTSTRAP_OPERATOR_PASSWORD'):
    raise SystemExit('Invalid .env.platform-local; existing credentials were not changed.')
compose = ['docker', 'compose', '--env-file', '.env', '--env-file', '.env.platform-local', '--profile', 'app', '--profile', 'control']
def run(args, env=None):
    subprocess.run(compose + args, env=env, check=True)
run(['build', 'api', 'worker', 'dispatcher', 'scheduler', 'control', 'provisioner'])
child_env = {**os.environ, 'MIGRATION_DATABASE_URL': 'postgres://estude_owner:local_owner_password@postgres:5432/estude_saas?sslmode=disable'}
run(['run', '--rm', '--no-deps', '-e', 'MIGRATION_DATABASE_URL', 'control', '/app/estude', 'migrate-control'], child_env)
if not existing.stdout.strip():
    child_env['BOOTSTRAP_OPERATOR_PASSWORD'] = values['BOOTSTRAP_OPERATOR_PASSWORD']
    run(['run', '--rm', '--no-deps', '-e', 'MIGRATION_DATABASE_URL', '-e', 'BOOTSTRAP_OPERATOR_PASSWORD', 'control', '/app/estude', 'operator-create', '--account', 'saas.admin'], child_env)
# CheckSchema validates the complete manifest. Restart all runtime binaries with
# the new image after adding a control migration, preserving PostgreSQL volumes.
run(['up', '-d', '--no-build', 'api', 'worker', 'dispatcher', 'scheduler', 'control', 'provisioner'])
print('Console ready: http://platform.localhost:3005/platform')
print('Credentials: .env.platform-local (mode 0600). Run npm run dev in ../estude-saas-admin.')
