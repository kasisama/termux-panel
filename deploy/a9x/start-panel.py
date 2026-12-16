"""Wait for the configured address during boot, then hand over to the panel."""
import errno
import os
import socket
import time

address = os.environ["PANEL_IP"]
socket.inet_pton(socket.AF_INET, address)
if address == "0.0.0.0":
    raise ValueError("Choose one interface address")
while True:
    try:
        with socket.socket() as probe:
            probe.bind((address, 0))
        break
    except OSError as exc:
        if exc.errno != errno.EADDRNOTAVAIL:
            raise
        time.sleep(5)
os.execl("./panel", "panel", "-config", "panel.yaml", "-listen", f"{address}:7431")
