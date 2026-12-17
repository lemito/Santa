#!/usr/bin/env python3
"""Round-trip the disposable CI database, including real closed-game snapshots."""
import hashlib
import os
from pathlib import Path
import subprocess
import tempfile
import urllib.parse
import uuid

container = os.environ['SANTA_PG_CONTAINER']
user = os.environ['SANTA_PG_USER']
database = os.environ['SANTA_PG_DATABASE']
image = os.environ['SANTA_CI_IMAGE']
restored = 'santa_restore_' + uuid.uuid4().hex
url = urllib.parse.urlsplit(os.environ['DATABASE_URL'])
restore_url = urllib.parse.urlunsplit(url._replace(path='/' + restored))
tables = ['AspNetUsers', 'SantaGoSessions', 'Games', 'Participants', 'Exclusions',
          'Assignments', 'Draws', 'GameGiftGraphs', 'SantaGoSchemaMigrations']


def docker(*args, **kwargs):
    return subprocess.run(['docker', *args], check=True, **kwargs)


def query(db, sql):
    return docker('exec', container, 'psql', '-XAt', '-v', 'ON_ERROR_STOP=1',
                  '-U', user, '-d', db, '-c', sql, capture_output=True).stdout


def hashes(db):
    return {table: hashlib.sha256(query(db,
            f'''SELECT COALESCE(jsonb_agg(to_jsonb(t) ORDER BY to_jsonb(t)), '[]'::jsonb)
                FROM "{table}" t''')).hexdigest() for table in tables}


assert int(query(database, 'SELECT count(*) FROM "GameGiftGraphs"')) > 0, 'No real graph fixtures'
before = hashes(database)
created = False
try:
    with tempfile.TemporaryDirectory(prefix='santa-backup-') as directory:
        backup = Path(directory) / 'database.dump'
        with backup.open('wb') as output:
            docker('exec', container, 'pg_dump', '-U', user, '-Fc', database, stdout=output)
        docker('exec', container, 'createdb', '-U', user, restored)
        created = True
        with backup.open('rb') as source:
            docker('exec', '-i', container, 'pg_restore', '--exit-on-error', '-U', user,
                   '-d', restored, stdin=source)
        assert hashes(restored) == before, 'Backup/restore changed rows'
        for _ in range(2):
            docker('run', '--rm', '--network', 'host',
                   '-e', 'ASPNETCORE_ENVIRONMENT=Testing', '-e', 'DATABASE_URL=' + restore_url,
                   image, '--migrate')
        assert hashes(restored) == before, 'Repeated image migration changed restored rows'
        print('PASS: pg_dump/restore and repeated image migration preserve all rows and graph snapshots')
finally:
    if created:
        docker('exec', container, 'dropdb', '-U', user, restored)
