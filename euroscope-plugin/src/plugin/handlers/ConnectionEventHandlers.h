#pragma once
#include "ConnectionEventHandler.h"


namespace FlightStrips::handlers {

class ConnectionEventHandlers {
    public:
        void Clear();
        void OnOnline() const;
        void OnSessionChanged(const std::string& identity) const;
        void OnMembershipRemoved(const std::string& airport, const std::string& membershipId) const;
        void RegisterHandler(const std::shared_ptr<ConnectionEventHandler>& handler);
    private:
        std::list<std::shared_ptr<ConnectionEventHandler>> m_handlers;
    };

};

// FlightStrip
