import os


def charge(key, region):
    return key + region + os.environ["CURRENCY"]
