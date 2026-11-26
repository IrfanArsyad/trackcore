#!/usr/bin/env python3
"""Refresh parity/protocol-candidates.csv and parity/feature-matrix.csv from
the implementation evidence (TC-31-008/009/010).

* protocol-candidates.csv: status FIXTURE-PARITY when protocols/<id>/PARITY.md
  exists and the adapter is registered; firmware column states that no
  physical device has been verified (never claimed without evidence).
* feature-matrix.csv: status from docs/traceability.csv — IMPLEMENTED-TESTED
  when every evidence item is concrete, PENDING-EVIDENCE otherwise; the
  test_evidence column carries the traceability evidence.
"""
import csv, os, re, sys

app = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
alias = {'queclink': 'gl200'}

def read(p):
    with open(p, encoding='utf-8-sig', newline='') as f:
        return list(csv.DictReader(f))

def write(p, rows, cols):
    with open(p, 'w', encoding='utf-8', newline='') as f:
        w = csv.DictWriter(f, fieldnames=cols)
        w.writeheader()
        w.writerows(rows)

ports = {}
for r in read(os.path.join(app, 'parity/upstream/ports.csv')):
    ports[r['class'].lower()] = r['port']
allgo = open(os.path.join(app, 'protocols/all/all.go'), encoding='utf-8').read()

rows = read(os.path.join(app, 'parity/protocol-candidates.csv'))
for r in rows:
    pid = alias.get(r['protocol'], r['protocol'])
    parity = os.path.join(app, 'protocols', pid, 'PARITY.md')
    registered = re.search(r'\b' + re.escape(pid) + r'\.New\(\)', allgo) is not None
    r['port'] = ports.get(pid, r.get('port', ''))
    if os.path.exists(parity) and registered:
        r['status'] = 'FIXTURE-PARITY'
        r['baseline'] = 'Traccar v6.17.0 @45ae7321 (pinned)'
        r['firmware'] = 'NOT VERIFIED ON PHYSICAL DEVICE'
        r['evidence'] = f'protocols/{pid}/PARITY.md; tests/fixtures/protocols/{pid}/'
    else:
        r['status'] = 'NOT-IMPLEMENTED'
write(os.path.join(app, 'parity/protocol-candidates.csv'), rows, list(rows[0].keys()))

# Evidence exists but the acceptance target is not (fully) met: never hide it.
overrides = {
    'TC-31-004': 'PARTIAL: 100/1k/5k meet P95<1s; 10k not met on lab host (tests/load/RESULTS.md)',
    'TC-31-005': 'PARTIAL: reconnect storms pass; 30-min soak only, 72h soak not performed',
}
trace = {r['id']: r['evidence'] for r in read(os.path.join(app, 'docs/traceability.csv'))}
fm = read(os.path.join(app, 'parity/feature-matrix.csv'))
for r in fm:
    ev = trace.get(r['id'], '')
    r['baseline'] = 'Traccar v6.17.0 @45ae7321 (pinned)'
    r['test_evidence'] = ev
    r['status'] = 'PENDING-EVIDENCE' if (not ev or 'PENDING-' in ev) else 'IMPLEMENTED-TESTED'
    if r['id'] in overrides:
        r['status'] = overrides[r['id']]
write(os.path.join(app, 'parity/feature-matrix.csv'), fm, list(fm[0].keys()))

from collections import Counter
print('protocols:', Counter(r['status'] for r in rows))
print('features:', Counter(r['status'] for r in fm))
