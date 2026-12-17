# ============================================
# PowerShell Configuration (Similar to Oh My Zsh)
# ============================================

# Oh My Posh Theme Initialization
function Initialize-OhMyPosh {
    $ompTheme = "paradox"  # Available themes: paradox, agnoster, powerlevel10k, etc.
    if (Get-Command oh-my-posh -ErrorAction SilentlyContinue) {
        oh-my-posh init pwsh --config "$env:POSH_THEMES_PATH\$ompTheme.omp.json" | Invoke-Expression
    }
}

# PSReadLine Configuration (similar to zsh-autosuggestions and zsh-syntax-highlighting)
function Initialize-PSReadLine {
    if (Get-Module PSReadLine -ListAvailable) {
        Import-Module PSReadLine

        # Syntax highlighting (like zsh-syntax-highlighting)
        Set-PSReadLineOption -Colors @{
            Command = 'Green'
            Parameter = 'Yellow'
            String = 'DarkCyan'
            Comment = 'DarkGray'
            Keyword = 'Magenta'
        }

        # Key bindings
        Set-PSReadLineKeyHandler -Key Tab -Function MenuComplete
        Set-PSReadLineKeyHandler -Key UpArrow -Function HistorySearchBackward
        Set-PSReadLineKeyHandler -Key DownArrow -Function HistorySearchForward
        Set-PSReadLineKeyHandler -Key Ctrl+d -Function DeleteCharOrExit

        # History settings
        Set-PSReadLineOption -MaximumHistoryCount 10000
        Set-PSReadLineOption -HistorySearchCursorMovesToEnd

        # History prediction (PowerShell 7+ only, like zsh-autosuggestions)
        $psVersion = $PSVersionTable.PSVersion.Major
        if ($psVersion -ge 7) {
            Set-PSReadLineOption -PredictionSource History
            Set-PSReadLineOption -PredictionViewStyle ListView
        }
    }
}

# Git Integration (like git plugin)
function Initialize-GitSupport {
    if (Get-Module posh-git -ListAvailable) {
        Import-Module posh-git

        # Git prompt settings - clean display
        $Global:GitPromptSettings.BeforePath = ''
        $Global:GitPromptSettings.AfterPath = ''
        $Global:GitPromptSettings.BeforeStatus = ' ['
        $Global:GitPromptSettings.AfterStatus = ']'

        # Show branch name and status
        $Global:GitPromptSettings.EnableFileStatus = $true
        $Global:GitPromptSettings.ShowStatusWhenZero = $true

        # Simplified status symbols (cleaner look)
        $Global:GitPromptSettings.LocalDefaultStatusSymbol = ''
        $Global:GitPromptSettings.LocalWorkingStatusSymbol = ''
        $Global:GitPromptSettings.LocalStagedStatusSymbol = ''

    } else {
        # Simple Git prompt (if posh-git not installed)
        function prompt {
            $currentPath = Get-Location
            $gitBranch = git rev-parse --abbrev-ref HEAD 2>$null
            if ($gitBranch) {
                Write-Host "$currentPath [" -NoNewline -ForegroundColor Cyan
                Write-Host "$gitBranch" -NoNewline -ForegroundColor Green
                Write-Host "]$" -NoNewline -ForegroundColor Cyan
            } else {
                Write-Host "$currentPath $" -NoNewline -ForegroundColor Cyan
            }
            return " "
        }
    }
}

# Common Aliases (like Zsh plugins)
function Initialize-Aliases {
    # Directory navigation
    function ... { Set-Location ../.. }
    function .... { Set-Location ../../.. }
    function home { Set-Location $HOME }

    # Git shortcuts
    function gs { git status }
    function ga { git add . }
    function gc { git commit }
    function gp { git push }
    function gl { git log --oneline --graph --decorate -10 }
    function gd { git diff }

    # Utility shortcuts
    function ll { Get-ChildItem -Force | Format-Table -AutoSize }
    function which { Get-Command $args[0] | Select-Object -ExpandProperty Source }

    # System management
    function upgrade {
        winget upgrade --all
    }
}

# Colored output functions
function Initialize-ColoredOutput {
    # Like colored-man-pages plugin
    $env:LESS_TERMCAP_mb = "$([char]27)[1;31m"
    $env:LESS_TERMCAP_md = "$([char]27)[1;31m"
    $env:LESS_TERMCAP_me = "$([char]27)[0m"
    $env:LESS_TERMCAP_se = "$([char]27)[0m"
    $env:LESS_TERMCAP_so = "$([char]27)[1;44;33m"
    $env:LESS_TERMCAP_ue = "$([char]27)[0m"
    $env:LESS_TERMCAP_us = "$([char]27)[1;32m"
}

# Initialize all configurations
Initialize-OhMyPosh
Initialize-PSReadLine
Initialize-GitSupport
Initialize-Aliases
Initialize-ColoredOutput
