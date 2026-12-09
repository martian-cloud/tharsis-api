import { Autocomplete, AutocompleteInputChangeReason, Box, Chip, CircularProgress, TextField, Typography } from "@mui/material";
import match from 'autosuggest-highlight/match';
import parse from 'autosuggest-highlight/parse';
import graphql from 'babel-plugin-relay/macro';
import throttle from 'lodash.throttle';
import React, { useEffect, useState } from "react";
import { useRelayEnvironment } from "react-relay/hooks";
import { fetchQuery } from "relay-runtime";
import { ModuleVersionAutocompleteQuery } from "./__generated__/ModuleVersionAutocompleteQuery.graphql";

interface Props {
    registryNamespace: string
    moduleName: string
    system: string
    value: string | null
    onSelected: (value: string | null) => void
}

function ModuleVersionAutocomplete({ registryNamespace, moduleName, system, value, onSelected }: Props) {
    const environment = useRelayEnvironment();

    const [options, setOptions] = useState<string[] | null>(null);
    const [loading, setLoading] = useState<boolean>(false);
    const [inputValue, setInputValue] = useState('');
    // The text the user typed. It is kept apart from inputValue, which also holds the selected version, so
    // that opening the list after a version is selected still shows every version.
    const [search, setSearch] = useState('');
    // The module's latest version, which gets a "latest" tag in the list.
    const [latestVersion, setLatestVersion] = useState<string | null>(null);

    const fetch = React.useMemo(
        () =>
            throttle(
                (
                    request: { input: string },
                    callback: (results?: string[], latest?: string | null) => void,
                ) => {
                    fetchQuery<ModuleVersionAutocompleteQuery>(
                        environment,
                        graphql`
                            query ModuleVersionAutocompleteQuery($registryNamespace: String!, $moduleName: String!, $system: String!, $versionSearch: String) {
                                terraformModule(registryNamespace: $registryNamespace, moduleName: $moduleName, system: $system) {
                                    versions(first: 50, search: $versionSearch, sort: CREATED_AT_DESC) {
                                        edges {
                                            node {
                                                version
                                                latest
                                            }
                                        }
                                    }
                                }
                            }
                        `, { registryNamespace, moduleName, system, versionSearch: request.input },
                        { fetchPolicy: 'network-only' }
                    ).toPromise().then(async response => {
                        const edges = response?.terraformModule?.versions.edges ?? [];
                        const options = edges.map(edge => edge?.node?.version as string);
                        callback(options, edges.find(edge => edge?.node?.latest)?.node?.version ?? null)
                    });
                },
                300
            ),
        [environment, registryNamespace, moduleName, system]
    );

    useEffect(() => {
        let active = true;

        setLoading(true);

        fetch({ input: search }, (results?: string[], latest?: string | null) => {
            if (active) {
                setOptions(results ?? []);
                // An unfiltered list sets the latest version, which also clears it when the module changes. A search
                // can leave the latest version out of the results, so then the one already known is kept.
                if (latest || !search) {
                    setLatestVersion(latest ?? null);
                }
                setLoading(false)
            }
        });

        return () => {
            active = false;
        }
    }, [fetch, search]);

    return (
        <Autocomplete
            size="small"
            value={value}
            onChange={(event: React.SyntheticEvent, value: string | null) => onSelected(value)}
            inputValue={inputValue}
            isOptionEqualToValue={(option: string, value: string | null) => option === value}
            onInputChange={(event: React.SyntheticEvent<Element, Event>, newValue: string, reason: AutocompleteInputChangeReason) => {
                setInputValue(newValue ?? '');
                setSearch(reason === 'input' ? newValue ?? '' : '');
            }}
            options={options ?? []}
            loading={loading}
            renderInput={(params) =>
                <TextField
                    {...params}
                    placeholder="Version"
                    label="Version"
                    slotProps={{
                        ...params.slotProps,

                        input: {
                            ...params.slotProps.input,
                            endAdornment: (
                                <React.Fragment>
                                    {loading ? <CircularProgress color="inherit" size={20} /> : null}
                                    {params.slotProps.input.endAdornment}
                                </React.Fragment>
                            ),
                        }
                    }} />}
            renderOption={(props: React.HTMLAttributes<HTMLLIElement>, option: string, { inputValue }) => {
                const matches = match(option, inputValue)
                const parts = parse(option, matches)
                const { key, ...otherProps } = props as any;
                return (
                    <Box component="li" key={key} {...otherProps}>
                        <Box
                            sx={{
                                width: "100%",
                                display: "flex",
                                justifyContent: "space-between",
                                alignItems: "center"
                            }}>
                            <Box>
                                <Typography>
                                    {parts.map((part: { text: string, highlight: boolean }, index: number) => (
                                        <span
                                            key={index}
                                        >
                                            {part.text}
                                        </span>
                                    ))}
                                </Typography>
                            </Box>
                            {option === latestVersion && <Chip size="small" color="secondary" sx={{ marginLeft: 1 }} label="latest" />}
                        </Box>
                    </Box>
                );
            }}
        />
    );
}

export default ModuleVersionAutocomplete
