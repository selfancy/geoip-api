"""Download catalog inputs, retrying interrupted transfers without mixing versions."""
import http.client
from pathlib import Path
import shutil
import sys
import time
from urllib.request import Request, urlopen


def download(url, path):
    print(f'Downloading {path.name}', flush=True)
    validator = None
    for attempt in range(6):
        headers = {'User-Agent': 'selfancy/geoip-api (catalog builder)'}
        offset = path.stat().st_size if validator and path.exists() else 0
        if offset:
            headers.update({'Range': f'bytes={offset}-', 'If-Range': validator})
        try:
            with urlopen(Request(url, headers=headers), timeout=90) as response:
                partial = response.status == 206
                if partial and not response.headers.get('Content-Range', '').startswith(f'bytes {offset}-'):
                    raise OSError('unexpected content range')
                validator = response.headers.get('ETag') or response.headers.get('Last-Modified')
                expected = response.headers.get('Content-Length')
                with path.open('ab' if partial else 'wb') as out:
                    shutil.copyfileobj(response, out, length=256 * 1024)
                    size = out.tell() - (offset if partial else 0)
                    if not size or (expected and size != int(expected)):
                        raise OSError('incomplete download')
                return
        except (OSError, http.client.HTTPException) as exc:
            if attempt == 5:
                raise
            print(f'Retrying {path.name}: {exc}', flush=True)
            time.sleep(2 ** attempt)


if __name__ == '__main__':
    inputs, data = map(Path, sys.argv[1:])
    for directory in (inputs, data):
        directory.mkdir(parents=True, exist_ok=True)
    for filename in ('countryInfo.txt', 'admin1CodesASCII.txt', 'cities1000.zip', 'alternateNamesV2.zip', 'allCountries.zip'):
        folder = 'zip' if filename == 'allCountries.zip' else 'dump'
        download(f'https://download.geonames.org/export/{folder}/{filename}', inputs / filename)
    for kind in ('ASN', 'City', 'Country'):
        filename = f'GeoLite2-{kind}.mmdb'
        download(f'https://github.com/P3TERX/GeoLite.mmdb/releases/latest/download/{filename}', data / filename)
