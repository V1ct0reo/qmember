"""python -m qmember_ai serve | fetch <model>… | list | bench"""

from __future__ import annotations

import argparse
import logging
import os
from pathlib import Path

from . import models


def main() -> None:
    p = argparse.ArgumentParser(prog="qmember_ai")
    p.add_argument("--models", type=Path, default=Path(os.environ.get("QMEMBER_AI_MODELS", "~/.cache/qmember-ai")).expanduser(), help="where the models are kept")
    sub = p.add_subparsers(dest="command", required=True)
    s = sub.add_parser("serve", help="answer the qmember server")
    s.add_argument("--listen", default="127.0.0.1:8795")
    s.add_argument("--ollama", default="http://127.0.0.1:11434")
    s.add_argument("--allow-restricted", action="store_true", help="also offer models whose licence allows research only")
    f = sub.add_parser("fetch", help="download models")
    f.add_argument("model", nargs="+", choices=list(models.BY_ID))
    sub.add_parser("list", help="the models that can be compared")
    b = sub.add_parser("bench", help="measure models on this machine (bench.py says what)")
    b.add_argument("model", nargs="+", choices=list(models.BY_ID))
    b.add_argument("--sets", type=Path, required=True)
    b.add_argument("--machine", default="", help="what to call this machine in the app")
    b.add_argument("--ollama", default="http://127.0.0.1:11434")
    b.add_argument("--no-cpu", action="store_true", help="titles: skip the slow run without the card")
    a = p.parse_args()

    if a.command == "serve":
        from .service import serve

        logging.basicConfig(level=logging.INFO, format="%(asctime)s %(levelname)s %(message)s")
        host, _, port = a.listen.rpartition(":")
        serve(host.strip("[]"), int(port), a.models, a.ollama, a.allow_restricted)
    elif a.command == "fetch":
        from .fetch import fetch

        for m in a.model:
            fetch(models.BY_ID[m], a.models)
    elif a.command == "bench":
        from .bench import main as bench
        from .describe import Ollama
        from .runtime import Runtime

        bench(Runtime(a.models), Ollama(a.ollama), a.sets, a.model, a.machine, a.no_cpu)
    else:
        for m in models.ALL:
            print(f"{m.id:18} {m.task:9} {m.needs_gb:>3} GB  {m.licence:12} {m.note}")


if __name__ == "__main__":
    main()
