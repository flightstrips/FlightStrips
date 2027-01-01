#include <gtest/gtest.h>
#include "recordings/RecordingService.h"

namespace FlightStrips::recordings {
    TEST(RecordingServiceTest, OnlyPrimaryRecordsForTheSameController) {
        const ConnectionState primary{.connection_type = CONNECTION_TYPE_DIRECT, .callsign = "EKDK_CTR"};
        const ConnectionState proxy{.connection_type = CONNECTION_TYPE_VIA_PROXY, .callsign = "EKDK_CTR"};
        EXPECT_TRUE(CanRecordController(EuroScopePlugIn::CONNECTION_TYPE_DIRECT, primary, 6));
        EXPECT_FALSE(CanRecordController(EuroScopePlugIn::CONNECTION_TYPE_VIA_PROXY, proxy, 6));
    }

    TEST(RecordingServiceTest, RejectsProxyEventsBeforeNextTimerUpdatesConnectionState) {
        const ConnectionState state{.connection_type = CONNECTION_TYPE_DIRECT};
        EXPECT_FALSE(CanRecordController(EuroScopePlugIn::CONNECTION_TYPE_VIA_PROXY, state, 6));
    }

    TEST(RecordingServiceTest, PlaybackAndSimulationsAreNotOnTheNetwork) {
        EXPECT_TRUE(IsOnNetwork(CONNECTION_TYPE_DIRECT));
        EXPECT_TRUE(IsOnNetwork(CONNECTION_TYPE_VIA_PROXY));
        for (const auto type : {CONNECTION_TYPE_NO, CONNECTION_TYPE_PLAYBACK, CONNECTION_TYPE_SWEATBOX,
                               CONNECTION_TYPE_SIMULATOR_CLIENT, CONNECTION_TYPE_SIMULATOR_SERVER}) {
            EXPECT_FALSE(IsOnNetwork(type)) << type;
        }
    }

    TEST(RecordingServiceTest, ExcludesObserversAndNonLiveConnections) {
        ConnectionState state{.connection_type = CONNECTION_TYPE_DIRECT};
        EXPECT_FALSE(CanRecordController(CONNECTION_TYPE_DIRECT, state, 0));
        state.prefer_sweatbox = true;
        EXPECT_FALSE(CanRecordController(CONNECTION_TYPE_DIRECT, state, 6));
        state.prefer_sweatbox = false;
        for (const auto type : {CONNECTION_TYPE_NO, CONNECTION_TYPE_PLAYBACK, CONNECTION_TYPE_SWEATBOX,
                               CONNECTION_TYPE_SIMULATOR_CLIENT, CONNECTION_TYPE_SIMULATOR_SERVER}) {
            state.connection_type = type;
            EXPECT_FALSE(CanRecordController(type, state, 6)) << type;
        }
    }
}
