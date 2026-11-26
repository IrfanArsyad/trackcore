import re, sys, csv
src = open(sys.argv[1], encoding='utf-8').read()
# match declarations: public static final ConfigKey<T> NAME = new XxxConfigKey( "key", List.of(KeyType.A, KeyType.B) [, default] );
pat = re.compile(r'public static final (ConfigKey|ConfigSuffix)<(\w+)>\s+(\w+)\s*=\s*new\s+(?:ProtocolConfig\.)?(\w+)\(\s*"([^"]+)"\s*,\s*List\.of\(([^)]*)\)\s*(?:,\s*([^;]*?))?\s*\);', re.S)
w = csv.writer(sys.stdout, lineterminator='\n')
w.writerow(['key','kind','type','const','scopes','default'])
n=0
for m in pat.finditer(src):
    kind, typ, const, cls, key, scopes, default = m.groups()
    scopes = ';'.join(s.strip().replace('KeyType.','') for s in scopes.split(',') if s.strip())
    d = (default or '').strip()
    d = re.sub(r'\s+', ' ', d)
    if d.startswith('"') and d.endswith('"'): d = d[1:-1]
    d = d.rstrip('L') if re.fullmatch(r'-?\d+L', d) else d
    w.writerow([key, 'suffix' if kind=='ConfigSuffix' else 'key', typ, const, scopes, d])
    n+=1
print(n, file=sys.stderr)
