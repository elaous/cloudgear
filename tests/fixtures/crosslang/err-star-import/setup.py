from cloudgear import functions
from helpers import *  # noqa: F403

router = functions.Router("aws", artifact="build/python/app.zip")
