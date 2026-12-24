"""Build an offline geographic catalog: python3 full/build.py INPUT_DIR OUTPUT_DB."""

import argparse
from contextlib import closing
from pathlib import Path
import sqlite3
from tempfile import TemporaryDirectory
from zipfile import ZipFile
from babel import Locale


# GeoNames admin1 codes are mostly FIPS, not ISO 3166-2. Fill gaps in the
# MaxMind crosswalk using geonames.org/CN/administrative-division-china.html.
CN = dict(zip('01 02 03 04 05 06 07 08 09 10 11 12 13 14 15 16 18 19 20 21 22 23 24 25 26 28 29 30 31 32 33'.split(),
              'AH ZJ JX JS JL QH FJ HL HA HE HN HB XJ XZ GS GX GZ LN NM NX BJ SH SX SD SN TJ YN GD HI SC CQ'.split()))
LANGS = {b'en': 'en', b'de': 'de', b'fr': 'fr', b'es': 'es', b'ru': 'ru', b'ja': 'ja',
         b'zh': 'zh-CN', b'zh-cn': 'zh-CN', b'zh-hans': 'zh-CN', b'pt': 'pt-BR', b'pt-br': 'pt-BR'}

SCHEMA = """
CREATE TABLE places(
    id INTEGER PRIMARY KEY, kind TEXT NOT NULL, code TEXT NOT NULL,
    country_code TEXT NOT NULL, region_code TEXT NOT NULL DEFAULT '', name TEXT NOT NULL,
    population INTEGER NOT NULL DEFAULT 0, latitude REAL, longitude REAL,
    time_zone TEXT NOT NULL DEFAULT '', continent_code TEXT NOT NULL DEFAULT '',
    iso3 TEXT NOT NULL DEFAULT '', iso_numeric TEXT NOT NULL DEFAULT '', capital TEXT NOT NULL DEFAULT '',
    currency_code TEXT NOT NULL DEFAULT '', currency_name TEXT NOT NULL DEFAULT '',
    phone_code TEXT NOT NULL DEFAULT '', tld TEXT NOT NULL DEFAULT '', languages TEXT NOT NULL DEFAULT '',
    feature_code TEXT NOT NULL DEFAULT '', tier INTEGER NOT NULL DEFAULT 0,
    locality_type TEXT NOT NULL DEFAULT ''
);
CREATE TABLE names(place_id INTEGER, lang TEXT, name TEXT, folded TEXT, PRIMARY KEY(place_id,lang,name));
CREATE TABLE postal(country_code TEXT, post_code TEXT, name TEXT, region_code TEXT, latitude REAL, longitude REAL, place_id INTEGER);
CREATE TABLE labels(kind TEXT, code TEXT, lang TEXT, name TEXT, PRIMARY KEY(kind,code,lang));
CREATE TABLE asns(number INTEGER PRIMARY KEY, org TEXT);
"""

INDEXES = """
CREATE INDEX by_country ON places(kind,country_code,region_code,population DESC,id);
CREATE UNIQUE INDEX region_key ON places(country_code,region_code) WHERE kind='region';
CREATE INDEX by_region ON places(kind,region_code,country_code);
CREATE INDEX by_population ON places(kind,population DESC,id);
CREATE INDEX by_code ON places(code);
CREATE INDEX by_name ON names(folded);
CREATE INDEX postal_country ON postal(country_code,post_code);
CREATE INDEX postal_code ON postal(post_code COLLATE NOCASE,country_code);
CREATE VIRTUAL TABLE spatial USING rtree(id,min_lat,max_lat,min_lon,max_lon);
INSERT INTO spatial SELECT id,latitude,latitude,longitude,longitude FROM places WHERE kind='city';
CREATE VIRTUAL TABLE names_fts USING fts5(folded,content='names',content_rowid='rowid',tokenize='trigram');
INSERT INTO names_fts(names_fts) VALUES('rebuild');
INSERT INTO names_fts(names_fts) VALUES('optimize');
ANALYZE;
"""


def rows(path):
    with path.open(encoding='utf-8-sig') as f:
        for line in f:
            if line.strip() and not line.startswith('#'):
                yield line.rstrip('\r\n').split('\t')


def zipped(folder, stem):
    with ZipFile(folder / (stem + '.zip')) as archive:
        with archive.open(stem + '.txt') as f:
            for line in f:
                yield line.rstrip(b'\r\n')


SUFFIXES = {'\u8857\u9053': 'subdistrict', '\u9547': 'town', '\u4e61': 'town',
            '\u6751': 'village', '\u533a': 'district', '\u53bf': 'county', '\u5e02': 'city'}


def classify(country, feature, population, label):
    # Tiers are cumulative search scopes, not legal administrative ranks.
    if feature in ('PPLC', 'PPLA', 'PPLA2'):
        return 0, 'city'
    if country == 'CN':
        for suffix, kind in SUFFIXES.items():
            if label.endswith(suffix):
                return (1 if kind == 'town' else 2), kind
        return 2, 'locality'
    if feature in ('PPL', 'PPLA3', 'PPLA4', 'PPLA5'):
        return (0, 'city') if population >= 50000 else (1, 'town')
    return 2, 'locality'


def places(db, folder):
    aliases = {}
    continents = {}
    for row in rows(folder / 'countryInfo.txt'):
        cc, name, gid = row[0], row[4], int(row[16])
        continents[cc] = row[8]
        aliases[gid] = (name, name, (), '')
        phone = row[12].strip()
        if phone and not phone.startswith('+'):
            phone = '+' + phone
        db.execute('''INSERT INTO places(id,kind,code,country_code,name,population,continent_code,
                      iso3,iso_numeric,capital,currency_code,currency_name,phone_code,tld,languages)
                      VALUES(?,'country',?,?,?,?,?,?,?,?,?,?,?,?,?)''',
                   (gid, cc, cc, name, int(row[7] or 0), row[8], row[1], row[2], row[5],
                    row[10], row[11], phone, row[9], row[15]))

    iso = dict(rows(folder / 'region.tsv'))
    regions = {}
    admin = list(rows(folder / 'admin1CodesASCII.txt'))
    reserved = {(key.split('.')[0], iso[gid]) for key, _, _, gid in admin if gid in iso}
    for key, name, ascii_name, gid in admin:
        cc, raw = key.split('.', 1)
        # An unmapped FIPS code may already identify a different ISO region.
        # Keep it distinct to avoid false parent joins and duplicate city rows.
        fallback = 'GN-' + raw if (cc, raw) in reserved else raw
        code = iso.get(gid) or (CN.get(raw, fallback) if cc == 'CN' else fallback)
        regions[cc, raw] = code
        aliases[int(gid)] = (name, ascii_name, (), '')
        db.execute('''INSERT INTO places(id,kind,code,country_code,region_code,name,continent_code)
                      VALUES(?,'region',?,?,?,?,?)''',
                   (int(gid), code, cc, code, name, continents.get(cc, '')))

    for line in zipped(folder, 'cities1000'):
        row = line.decode().split('\t')
        gid, cc, raw = int(row[0]), row[8], row[10]
        variants = row[3].split(',') if cc == 'CN' else ()
        aliases[gid] = (row[1], row[2], variants, row[11] if not row[12] else '')
        db.execute('''INSERT INTO places(id,kind,code,country_code,region_code,name,population,
                      latitude,longitude,time_zone,continent_code,feature_code) VALUES(?,'city',?,?,?,?,?,?,?,?,?,?)''',
                    (gid, str(gid), cc, regions.get((cc, raw), raw), row[1], int(row[14] or 0),
                     float(row[4]), float(row[5]), row[17], continents.get(cc, ''), row[7]))
    return aliases, regions


def names(db, folder, aliases):
    # Reject unrelated IDs before decoding the large multilingual dump.
    ids = {str(gid).encode(): gid for gid in aliases}
    best = {}
    chinese = {}
    for line in zipped(folder, 'alternateNamesV2'):
        fields = line.split(b'\t', 8)
        gid = ids.get(fields[1])
        if gid is None or fields[6] == b'1' or fields[7] == b'1':
            continue
        tag = fields[2].lower().replace(b'_', b'-')
        lang = LANGS.get(tag)
        if not lang or not fields[3].strip():
            continue
        if lang == 'zh-CN':
            chinese.setdefault(gid, set()).add(fields[3].decode().strip())
        # Prefer official, locale-specific, non-short forms; break ties by ID.
        rank = (fields[4] != b'1', tag != lang.lower().encode(), fields[5] == b'1', int(fields[0]))
        choices = best.setdefault(gid, {})
        if lang not in choices or rank < choices[lang][0]:
            choices[lang] = (rank, fields[3].decode().strip())

    # Some prefecture seats are tagged PPL or PPLA3. Fill gaps only when
    # there is no higher-ranked seat in the same Chinese admin2 division.
    seats = set()
    candidates = {}
    for gid, kind, country, feature, population in db.execute(
            'SELECT id,kind,country_code,feature_code,population FROM places ORDER BY id').fetchall():
        native, ascii_name, variants, admin2 = aliases[gid]
        labels = {lang: value for lang, (_, value) in best.pop(gid, {}).items()}
        labels.setdefault('en', ascii_name or native)
        short = labels.get('zh-CN', '')
        if country == 'CN' and short and kind in ('city', 'region'):
            # Never invent a suffix: only expand an exact short name found in the source.
            suffixes = ('\u7701', '\u5e02', '\u81ea\u6cbb\u533a') if kind == 'region' else SUFFIXES
            choices = chinese.get(gid, set()).union(variants)
            for suffix in suffixes:
                if short + suffix in choices:
                    labels['zh-CN'] = short + suffix
                    break
        tier, locality = 0, ''
        if kind == 'city':
            tier, locality = classify(country, feature, population, labels.get('zh-CN', ''))
            if country == 'CN' and len(admin2) == 4 and admin2.isdigit():
                if tier == 0:
                    seats.add(admin2)
                elif locality == 'city' and feature in ('PPL', 'PPLA3'):
                    candidates[admin2] = max(candidates.get(admin2, (0, 0)), (population, gid))
        db.execute('UPDATE places SET name=?,tier=?,locality_type=? WHERE id=?', (labels['en'], tier, locality, gid))
        for lang, name in labels.items():
            db.execute('INSERT INTO names VALUES(?,?,?,?)', (gid, lang, name, name.lower()))
        for name in sorted({native, ascii_name, short} - set(labels.values()) - {''}):
            db.execute("INSERT INTO names VALUES(?,'und',?,?)", (gid, name, name.lower()))
    for admin2, (_, gid) in candidates.items():
        if admin2 not in seats:
            db.execute('UPDATE places SET tier=0 WHERE id=?', (gid,))


def reference_names(db):
    continents = {'AF':'002','AS':'142','EU':'150','NA':'003','SA':'005','OC':'009','AN':'AQ'}
    currencies = [row[0] for row in db.execute("SELECT DISTINCT currency_code FROM places WHERE currency_code!=''")]
    for lang in sorted(set(LANGS.values())):
        locale = Locale.parse(lang, sep='-')
        for code, region in continents.items():
            if region in locale.territories:
                db.execute("INSERT INTO labels VALUES('continent',?,?,?)", (code, lang, locale.territories[region]))
        for code in currencies:
            if code in locale.currencies:
                db.execute("INSERT INTO labels VALUES('currency',?,?,?)", (code, lang, locale.currencies[code]))
        for cc, name in db.execute("SELECT country_code,name FROM places WHERE kind='country'").fetchall():
            if cc in locale.territories:
                label = locale.territories[cc]
                db.execute('''INSERT INTO names SELECT id,?,?,? FROM places p WHERE kind='country' AND country_code=?
                              AND NOT EXISTS (SELECT 1 FROM names WHERE place_id=p.id AND lang=?)''',
                           (lang, label, label.lower(), cc, lang))
    db.execute('''INSERT INTO labels SELECT 'capital',c.country_code,n.lang,n.name FROM places c
                  JOIN places p ON p.country_code=c.country_code AND p.feature_code='PPLC'
                  JOIN names n ON n.place_id=p.id AND n.lang!='und'
                  WHERE c.kind='country' AND c.capital!='' AND EXISTS
                  (SELECT 1 FROM names a WHERE a.place_id=p.id AND a.folded=lower(c.capital))
                  GROUP BY c.country_code,n.lang HAVING count(DISTINCT p.id)=1''')


def postal_rows(folder, regions, db):
    # Never translate by name alone: identical names can refer to different towns.
    cities = {}
    for gid, cc, region, name in db.execute("SELECT p.id,country_code,region_code,n.folded FROM places p JOIN names n ON n.place_id=p.id WHERE p.kind='city' AND n.lang IN ('en','und')"):
        key = cc, region, name
        if cities.setdefault(key, gid) != gid:
            cities[key] = None
    for line in zipped(folder, 'allCountries'):
        row = line.decode().split('\t')
        cc, raw = row[0], row[4]
        region = regions.get((cc, raw), raw)
        yield (cc, row[1], row[2], region,
               float(row[9]) if row[9] else None, float(row[10]) if row[10] else None,
               cities.get((cc, region, row[2].lower())) if region else None)


def build(folder, output):
    # Never publish a partial database. The staging directory is on the same filesystem.
    output.parent.mkdir(parents=True, exist_ok=True)
    with TemporaryDirectory(dir=output.parent) as tmp:
        staged = Path(tmp) / 'catalog.db'
        with closing(sqlite3.connect(staged)) as db:
            db.executescript('PRAGMA journal_mode=OFF; PRAGMA synchronous=OFF; PRAGMA cache_size=-65536;' + SCHEMA)
            aliases, regions = places(db, folder)
            names(db, folder, aliases)
            del aliases
            reference_names(db)
            db.executemany('INSERT INTO postal VALUES(?,?,?,?,?,?,?)', postal_rows(folder, regions, db))
            db.executemany('INSERT INTO asns VALUES(?,?)', rows(folder / 'asn.tsv'))
            db.executescript(INDEXES)
            if db.execute('PRAGMA quick_check').fetchone() != ('ok',):
                raise ValueError('SQLite validation failed')
            for table in ('places', 'names', 'spatial', 'postal', 'asns'):
                count = db.execute('SELECT count(*) FROM ' + table).fetchone()[0]
                if not count:
                    raise ValueError(f'No data in {table}')
                print(f'{table}: {count}', flush=True)
        staged.replace(output)


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('input_dir', type=Path)
    parser.add_argument('output_db', type=Path)
    args = parser.parse_args()
    build(args.input_dir, args.output_db)
