from .. import secrets  # noqa: F401
from cloudgear import functions

router = functions.Router("aws", artifact="build/python/app.zip")
