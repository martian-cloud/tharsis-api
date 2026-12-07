import { Box, CircularProgress, Typography } from "@mui/material";
import graphql from 'babel-plugin-relay/macro';
import { Suspense, useEffect } from "react";
import { PreloadedQuery, useFragment, usePreloadedQuery, useQueryLoader } from "react-relay/hooks";
import { Route, Routes, useLocation, useNavigate } from "react-router-dom";
import AdminDetailsDrawer from "./AdminAreaDetailsDrawer";
import { AdminAreaEntryPointFragment_me$key } from "./__generated__/AdminAreaEntryPointFragment_me.graphql";
import { AdminAreaQuery } from "./__generated__/AdminAreaQuery.graphql";
import AdminAreaRunners from "./runners/AdminAreaRunners";
import AdminAreaUsers from "./users/AdminAreaUsers";
import AdminAreaAnnouncementList from "./announcements/AdminAreaAnnouncementList";
import AdminAreaNewAnnouncement from "./announcements/AdminAreaNewAnnouncement";
import EditAdminAreaAnnouncement from "./announcements/EditAdminAreaAnnouncement";
import AdminAreaEmailOutboxList from "./emails/AdminAreaEmailOutboxList";
import AdminAreaEmailOutboxDetails from "./emails/AdminAreaEmailOutboxDetails";
import AdminAreaEmailSuppressionList from "./emails/AdminAreaEmailSuppressionList";
import AdminAreaSystemSettings from "./systemsettings/AdminAreaSystemSettings";
import AdminAreaConfigurationPage from "./systemsettings/AdminAreaConfigurationPage";
import AdminAreaResourceLimitsPage from "./systemsettings/AdminAreaResourceLimitsPage";
import AdminAreaLogs from "./logs/AdminAreaLogs";
import AdminAreaAuditEvent from "./auditevents/AdminAreaAuditEvent";
import AdminAreaAuditEvents from "./auditevents/AdminAreaAuditEvents";
import { PageLayoutProvider } from '../layout/PageLayoutContext';

const query = graphql`
     query AdminAreaQuery {
        ...AdminAreaEntryPointFragment_me
     }
 `;

function AdminAreaEntryPoint() {
    const [queryRef, loadQuery] = useQueryLoader<AdminAreaQuery>(query);

    useEffect(() => {
        loadQuery({}, { fetchPolicy: 'store-and-network' })
    }, [loadQuery])

    return queryRef != null ? <AdminArea queryRef={queryRef} /> : null;
}

interface Props {
    queryRef: PreloadedQuery<AdminAreaQuery>;
}

function AdminArea({ queryRef }: Props) {
    const navigate = useNavigate();
    const location = useLocation();

    const queryData = usePreloadedQuery<AdminAreaQuery>(query, queryRef);

    const data = useFragment<AdminAreaEntryPointFragment_me$key>(
        graphql`
            fragment AdminAreaEntryPointFragment_me on Query {
                me {
                    ... on User {
                        admin
                        adminModeEnabled
                    }
                }
            }`,
        queryData
    );

    useEffect(() => {
        if (location.pathname === '/admin') {
            navigate('users', { replace: true })
        }
    }, [location]);

    return (data.me?.adminModeEnabled ? <Box sx={{
        display: "flex"
    }}>
        <AdminDetailsDrawer />
        <Box component="main" sx={{ flexGrow: 1, minWidth: 0 }}>
            <Suspense fallback={<Box
                sx={{
                    width: '100%',
                    height: `calc(100vh - 64px)`,
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'center'
                }}
            >
                <CircularProgress />
            </Box>}>
                <PageLayoutProvider>
                    <Routes>
                        <Route index path={`users/*`} element={<AdminAreaUsers />} />
                        <Route path={`runners/*`} element={<AdminAreaRunners />} />
                        <Route path={`announcements`} element={<AdminAreaAnnouncementList />} />
                        <Route path={`announcements/new`} element={<AdminAreaNewAnnouncement />} />
                        <Route path={`announcements/:announcementId/edit`} element={<EditAdminAreaAnnouncement />} />
                        <Route path={`email_outbox`} element={<AdminAreaEmailOutboxList />} />
                        <Route path={`email_outbox/:outboxId`} element={<AdminAreaEmailOutboxDetails />} />
                        <Route path={`email_suppressions`} element={<AdminAreaEmailSuppressionList />} />
                        <Route path={`system_settings`} element={<AdminAreaSystemSettings />} />
                        <Route path={`configuration`} element={<AdminAreaConfigurationPage />} />
                        <Route path={`resource_limits`} element={<AdminAreaResourceLimitsPage />} />
                        <Route path={`logs`} element={<AdminAreaLogs />} />
                        <Route path={`audit_events`} element={<AdminAreaAuditEvents />} />
                        <Route path={`audit_events/:eventId`} element={<AdminAreaAuditEvent />} />
                    </Routes>
                </PageLayoutProvider>
            </Suspense>
        </Box>
    </Box> : <Box
        sx={{
            padding: 4,
            display: "flex",
            flexDirection: "column",
            alignItems: "center",
            justifyContent: "center",
            textAlign: "center"
        }}>
        <Typography variant="h6">You do not have access to the Admin Area</Typography>
        <Typography color="textSecondary">
            Contact the system administrator for information about access
        </Typography>
    </Box>);
}

export default AdminAreaEntryPoint;
