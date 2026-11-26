#!/usr/bin/env bash
# Regenerates upstream-derived golden fixtures from the pinned Traccar source
# (v6.17.0, commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562, Apache-2.0).
#
#   TRACKCORE_UPSTREAM_DIR=~/.cache/trackcore-upstream/traccar tests/fixtures/protocols/regen-upstream.sh [--check]
#
# Only files named upstream-*.json are generated; hand-written derived/synthetic
# fixtures in the same directories are never touched. Add one line per new
# protocol adapter below.
set -euo pipefail
cd "$(dirname "$0")/../../.."
: "${TRACKCORE_UPSTREAM_DIR:?set TRACKCORE_UPSTREAM_DIR to the pinned traccar checkout}"
mode=()
if [[ "${1:-}" == "--check" ]]; then mode=(-check); fi
gen() {
  local proto=$1 classes=$2
  go run ./internal/protocol/protocoltest/cmd/upstreamfixtures "${mode[@]}" \
    -upstream "$TRACKCORE_UPSTREAM_DIR" -protocol "$proto" -class "$classes" \
    -out "tests/fixtures/protocols/$proto"
}
gen gt06 Gt06ProtocolDecoderTest,Gt06FrameDecoderTest,Gt06ProtocolEncoderTest
gen teltonika TeltonikaProtocolDecoderTest,TeltonikaFrameDecoderTest,TeltonikaProtocolEncoderTest
gen osmand OsmAndProtocolDecoderTest
gen suntech SuntechProtocolDecoderTest,SuntechFrameDecoderTest,SuntechProtocolEncoderTest
gen navis NavisProtocolDecoderTest,NavisFrameDecoderTest,NavisProtocolEncoderTest
gen naviset NavisetProtocolDecoderTest,NavisetFrameDecoderTest
gen atrack AtrackProtocolDecoderTest,AtrackFrameDecoderTest
gen aplicom AplicomProtocolDecoderTest,AplicomFrameDecoderTest
gen meitrack MeitrackProtocolDecoderTest,MeitrackFrameDecoderTest,MeitrackProtocolEncoderTest
gen wialon WialonProtocolDecoderTest
gen progress ProgressProtocolDecoderTest
gen dualcam DualcamProtocolDecoderTest,DualcamFrameDecoderTest
gen xexun2 Xexun2ProtocolDecoderTest,Xexun2FrameDecoderTest,Xexun2FrameEncoderTest,Xexun2ProtocolEncoderTest
gen gl200 Gl200TextProtocolDecoderTest,Gl200BinaryProtocolDecoderTest,Gl200FrameDecoderTest
gen jt808 Jt808ProtocolDecoderTest,Jt808FrameDecoderTest,Jt808FrameEncoderTest,Jt808ProtocolEncoderTest
gen galileo GalileoProtocolDecoderTest,GalileoFrameDecoderTest,GalileoProtocolEncoderTest
gen ruptela RuptelaProtocolDecoderTest,RuptelaProtocolEncoderTest
gen bce BceProtocolDecoderTest,BceFrameDecoderTest,BceProtocolEncoderTest
gen topflytech TopflytechProtocolDecoderTest
gen gps103 Gps103ProtocolDecoderTest,Gps103ProtocolEncoderTest
gen tk103 Tk103ProtocolDecoderTest,Tk103FrameDecoderTest,Tk103ProtocolEncoderTest
gen h02 H02ProtocolDecoderTest,H02FrameDecoderTest,H02ProtocolEncoderTest
gen jt600 Jt600ProtocolDecoderTest,Jt600FrameDecoderTest,Jt600ProtocolEncoderTest
gen pt502 Pt502ProtocolDecoderTest,Pt502FrameDecoderTest,Pt502ProtocolEncoderTest
gen v680 V680ProtocolDecoderTest
gen tr20 Tr20ProtocolDecoderTest
gen skypatrol SkypatrolProtocolDecoderTest
gen gt02 Gt02ProtocolDecoderTest
gen carscop CarscopProtocolDecoderTest
gen manpower ManPowerProtocolDecoderTest
gen stb StbProtocolDecoderTest
gen b2316 B2316ProtocolDecoderTest
gen hoopo HoopoProtocolDecoderTest
gen techtocruz TechtoCruzProtocolDecoderTest,TechtoCruzFrameDecoderTest
gen flexapi FlexApiProtocolDecoderTest
gen dsf22 Dsf22ProtocolDecoderTest,Dsf22FrameDecoderTest
gen jido JidoProtocolDecoderTest
gen armoli ArmoliProtocolDecoderTest
gen teratrack TeraTrackProtocolDecoderTest
gen envotech EnvotechProtocolDecoderTest
