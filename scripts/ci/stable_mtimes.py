#!/usr/bin/env python3
"""CI で、チェックアウトしたファイルの更新時刻を、中身 (blob の hash) から決めた時刻にそろえる。

go test は、テストが読んだファイルの大きさと更新時刻が前と同じなら、前に通った結果を使う。
チェックアウトの更新時刻は毎回変わるので、そのままでは testdata や docs を読むテストが
毎回走り直しになる。中身から決めれば、中身が変わったときだけ時刻が変わる。
手元では使わない (make や エディタが更新時刻を見るため)。
"""
import os
import subprocess

BASE = 946684800  # 2000-01-01。2^28 秒 (約 8.5 年) を足しても、必ず過去になる。


def main() -> None:
    root = subprocess.check_output(["git", "rev-parse", "--show-toplevel"], text=True).rstrip("\n")
    os.chdir(root)
    dirs = {"."}
    out = subprocess.check_output(["git", "ls-tree", "-r", "-z", "HEAD"])
    for entry in out.split(b"\0"):
        if not entry:
            continue
        meta, path = entry.split(b"\t", 1)
        _, kind, sha = meta.split()
        name = os.fsdecode(path)
        if kind != b"blob" or not os.path.lexists(name):
            continue
        t = BASE + int(sha[:7], 16)
        os.utime(name, (t, t), follow_symlinks=False)
        d = os.path.dirname(name)
        while d and d not in dirs:
            dirs.add(d)
            d = os.path.dirname(d)
    # フォルダの中身の増減は、go test が一覧の中身で見る。
    for d in dirs:
        os.utime(d, (BASE, BASE))


if __name__ == "__main__":
    main()
