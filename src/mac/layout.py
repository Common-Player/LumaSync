"""Set the Finder window and icon positions directly, without automating Finder."""
import pathlib
import sys

from ds_store import DSStore
from mac_alias import Alias

volume = pathlib.Path(sys.argv[1])
background = Alias.for_file(str(volume / ".background.tiff"))
# Do not embed the build machine's private mount point.
background.volume.posix_path = b"/Volumes/LumaSync"
with DSStore.open(str(volume / ".DS_Store"), "w+") as view:
    view["."]["vSrn"] = ("long", 1)
    view["."]["icvl"] = ("type", b"icnv")
    view["."]["bwsp"] = dict(
        WindowBounds="{{185, 122}, {620, 380}}",
        ShowStatusBar=False, ContainerShowSidebar=False, PreviewPaneVisibility=False,
        SidebarWidth=0, ShowTabView=False, ShowToolbar=False, ShowPathbar=False,
        ShowSidebar=False,
    )
    view["."]["icvp"] = dict(
        viewOptionsVersion=1, backgroundType=2, backgroundImageAlias=background.to_bytes(),
        backgroundColorRed=1.0, backgroundColorGreen=1.0, backgroundColorBlue=1.0,
        gridOffsetX=0.0, gridOffsetY=0.0, gridSpacing=100.0, arrangeBy="none",
        showIconPreview=True, showItemInfo=False, labelOnBottom=True,
        textSize=13.0, iconSize=112.0, scrollPositionX=0.0, scrollPositionY=0.0,
    )
    view["LumaSync.app"]["Iloc"] = (151, 208)
    view["Applications"]["Iloc"] = (469, 208)
