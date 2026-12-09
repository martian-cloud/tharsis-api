import DeleteIcon from '@mui/icons-material/Delete';
import ConfigurationVersionIcon from '@mui/icons-material/UploadFileOutlined';
import { Box, Button, IconButton, List, ListItem, ListItemIcon, ListItemText, Stack, useTheme } from "@mui/material";
import { ChangeEvent } from "react";
import CopyButton from "../../../common/CopyButton";
import Link from "../../../routes/Link";
import SectionHeader from "./SectionHeader";
import { ConfigVersionRunDataOptions } from "./runForm";

interface Props {
    workspacePath: string
    data: ConfigVersionRunDataOptions
    onChange: (update: (options: ConfigVersionRunDataOptions) => ConfigVersionRunDataOptions) => void
}

function ConfigurationVersionSource({ workspacePath, data, onChange }: Props) {
    const theme = useTheme();

    return (
        <Box>
            <SectionHeader title="Upload tar.gz File" description="The configuration to plan, as a gzipped tar file." />
            <Box sx={{ mt: 2 }}>
                {data.existingId ?
                    // Shown like a chosen file. Removing it brings back the upload button.
                    <List disablePadding sx={{ border: `1px solid ${theme.palette.divider}`, width: 'fit-content', maxWidth: '100%' }}>
                        <ListItem
                            secondaryAction={
                                <IconButton aria-label="Remove the configuration version" onClick={() => onChange(options => ({ ...options, existingId: '' }))}>
                                    <DeleteIcon />
                                </IconButton>
                            }>
                            <ListItemIcon sx={{ minWidth: 36 }}>
                                <ConfigurationVersionIcon color="action" />
                            </ListItemIcon>
                            <ListItemText
                                primary={<Stack direction="row" spacing={1} sx={{ alignItems: "center" }}>
                                    {/* Opens in a new tab, so the form keeps its input. */}
                                    <Link
                                        color="secondary"
                                        underline="hover"
                                        to={`/groups/${workspacePath}/-/configuration_versions/${data.existingId}`}
                                        target="_blank"
                                        rel="noopener noreferrer"
                                        sx={{ fontFamily: 'monospace', fontSize: 16 }}
                                    >
                                        {`${data.existingId.substring(0, 8)}…`}
                                    </Link>
                                    <CopyButton data={data.existingId} toolTip="Copy configuration version ID" />
                                </Stack>}
                                secondary="From the last applied run"
                                sx={{ my: 0.5, mr: 2 }} />
                        </ListItem>
                    </List>
                    : data.file ?
                    <List sx={{ border: `1px solid ${theme.palette.divider}`, maxWidth: 400 }}>
                        <ListItem
                            secondaryAction={
                                <IconButton onClick={() => onChange(options => ({ ...options, file: null }))}>
                                    <DeleteIcon />
                                </IconButton>
                            }>
                            <ListItemText primary={data.file.name} />
                        </ListItem>
                    </List>
                    :
                    <Button
                        variant="outlined"
                        component="label"
                        color="secondary"
                        size="small"
                    >
                        Upload File
                        <input
                            type="file"
                            accept="application/x-gzip"
                            id="tarFile"
                            style={{ display: "none" }}
                            onChange={(event: ChangeEvent<HTMLInputElement>) => {
                                const file = event.target.files?.[0] ?? null;
                                onChange(options => ({ ...options, file }));
                            }}
                        />
                    </Button>
                }
            </Box>
        </Box>
    );
}

export default ConfigurationVersionSource
