import { useState } from 'react';
import { IconButton, Tooltip } from '@mui/material';
import CopyIcon from '@mui/icons-material/ContentCopy';
import { SxProps, Theme } from '@mui/material/styles';

interface Props {
    data: string
    toolTip: string
    sxCopyIconStyles?: SxProps<Theme>
    // size small is a compact button for dense rows, such as a value in a caption.
    size?: 'small' | 'medium'
}

function CopyButton({ data, toolTip, sxCopyIconStyles, size = 'medium' }: Props) {
    const [showCopyText, setShowCopyText] = useState(false);
    const [tooltipTitle, setTooltipTitle] = useState(toolTip);
    const small = size === 'small';
    const iconStyles = sxCopyIconStyles ?? (small ? { width: 13, height: 13 } : { width: 16, height: 16 });

    const handleClickCopyIcon = () => {
        navigator.clipboard.writeText(data);
        setTooltipTitle("Copied");
        setShowCopyText(true);
        setTimeout(() => {
            setShowCopyText(false);
            setTooltipTitle(toolTip);
        }, 2000);
    };

    const handleMouseEnter = () => {
        setTooltipTitle(toolTip);
        setShowCopyText(true);
    };

    const handleMouseLeave = () => {
        setShowCopyText(false);
    };

    return (
        <Tooltip
            title={tooltipTitle}
            placement="top"
            open={showCopyText}
            enterDelay={0}
            leaveDelay={0}
        >
            <IconButton
                size={size}
                aria-label={toolTip}
                sx={{
                    flexShrink: 0,
                    padding: small ? 0.375 : undefined,
                    opacity: '20%',
                    transition: 'ease',
                    transitionDuration: '300ms',
                    ":hover": {
                        opacity: '100%'
                    }
                }}
                onClick={handleClickCopyIcon}
                onMouseEnter={handleMouseEnter}
                onMouseLeave={handleMouseLeave}
            >
                <CopyIcon sx={{ ...iconStyles }} />
            </IconButton>
        </Tooltip>
    );
}

export default CopyButton;
