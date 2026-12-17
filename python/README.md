# looprail

Python package for the looprail standard protocol. It has no runtime dependencies.

The `looprail` command is a prerequisite for running a looprail. This package reads and writes protocol lines. The client that drives a run is a later change.

## Install

GitHub Releases is the channel while the organization's PyPI account is locked. A release is tagged `python-vYYYY.M.D` and is not marked latest, so the latest release stays the CLI.

Check `SHA256SUMS` on the release, then install the wheel:

```sh
pip install "looprail @ https://github.com/SkyG-Org/LoopRail/releases/download/python-vYYYY.M.D/looprail-YYYY.M.D-py3-none-any.whl"
```

A second release on the same day uses `python-vYYYY.M.D.post1` and the wheel `looprail-YYYY.M.D.post1-py3-none-any.whl`.

PyPI will use Trusted Publishing from `.github/workflows/python-release.yml` once a publisher is pending for this repository, that workflow and the protected `pypi` environment. The workflow stores no PyPI token.

`protocol.py` is generated from `looprail/looprail-std.schema.json`. Do not edit it.
