"""Runs one process of a Compute checkout for analysis_compute_test.go. It writes nothing into the checkout.

Usage (with python -B): serve_compute.py SRC api HOST PORT CERT KEY | SRC worker | SRC worker-dies-after-download
"""

import os
import sys

sys.dont_write_bytecode = True
source, role = sys.argv[1], sys.argv[2]
sys.path.insert(0, source)

if role == "api":
    import asyncio

    import uvicorn

    if sys.platform == "win32":
        asyncio.set_event_loop_policy(asyncio.WindowsSelectorEventLoopPolicy())
    uvicorn.run(
        "refinvest.app.main:app",
        host=sys.argv[3],
        port=int(sys.argv[4]),
        ssl_certfile=sys.argv[5],
        ssl_keyfile=sys.argv[6],
        log_level="warning",
        loop="none",
    )
else:
    from refinvest.app import trading_analytics_worker as worker

    if role == "worker-dies-after-download":
        download = worker.download_inputs

        def download_then_die(*arguments):
            download(*arguments)
            # Both grants are consumed now. Die as a killed process does: no handler, no release.
            os._exit(3)

        worker.download_inputs = download_then_die
    worker.trading_analytics_worker_main()
