# Run in a child scope so Invoke-Expression leaves the caller's preferences intact.
& {
    $ErrorActionPreference = 'Stop'

    function Sync-ProcessPath {
        $machine = [Environment]::GetEnvironmentVariable('Path', 'Machine')
        $user = [Environment]::GetEnvironmentVariable('Path', 'User')
        $extra = @(
            (Join-Path $HOME '.local\bin'),
            (Join-Path $HOME '.cargo\bin'),
            (Join-Path $HOME 'go\bin'),
            'C:\Program Files\Go\bin',
            'C:\Program Files\Git\cmd'
        ) | Where-Object { Test-Path -LiteralPath $_ -PathType Container }
        $combined = @($machine, $user) + $extra | Where-Object { $_ } | ForEach-Object { $_ -split ';' } |
            ForEach-Object { $_.Trim() } | Where-Object { $_ }
        $seen = [System.Collections.Generic.HashSet[string]]::new([System.StringComparer]::OrdinalIgnoreCase)
        $unique = foreach ($entry in $combined) {
            if ($seen.Add($entry)) { $entry }
        }
        $env:Path = $unique -join ';'
    }

    function Ensure-Prereq {
        param([string]$Command, [string]$WingetId)
        if (Get-Command $Command -CommandType Application -ErrorAction SilentlyContinue) {
            return
        }
        if (-not (Get-Command winget -CommandType Application -ErrorAction SilentlyContinue)) {
            throw "Install $Command (winget not found to install $WingetId automatically) and add it to PATH."
        }
        Write-Host "Installing $Command via winget ($WingetId)..."
        winget install --id $WingetId -e --accept-source-agreements --accept-package-agreements
        if ($LASTEXITCODE -ne 0) {
            throw "Failed to install $Command ($WingetId) via winget."
        }
        Sync-ProcessPath
        if (-not (Get-Command $Command -CommandType Application -ErrorAction SilentlyContinue)) {
            throw "$Command was installed but is not on PATH yet. Open a new terminal and rerun this script."
        }
    }

    function Clone-DotRepo {
        param([string]$SlugOrUrl, [string]$Dest)
        if ($SlugOrUrl -match '^(git@|ssh://|https?://)') {
            git clone $SlugOrUrl $Dest
            return
        }
        # Prefer SSH first when GitHub SSH keys are already configured, then fall back to gh / HTTPS.
        git clone "git@github.com:$SlugOrUrl.git" $Dest
        if ($LASTEXITCODE -eq 0) { return }
        if (Test-Path -LiteralPath $Dest) { Remove-Item -Recurse -Force -LiteralPath $Dest -ErrorAction SilentlyContinue }
        if (Get-Command gh -CommandType Application -ErrorAction SilentlyContinue) {
            gh repo clone $SlugOrUrl $Dest
            if ($LASTEXITCODE -eq 0) { return }
            if (Test-Path -LiteralPath $Dest) { Remove-Item -Recurse -Force -LiteralPath $Dest -ErrorAction SilentlyContinue }
        }
        git clone "https://github.com/$SlugOrUrl.git" $Dest
    }

    Sync-ProcessPath
    Ensure-Prereq -Command 'git' -WingetId 'Git.Git'
    Ensure-Prereq -Command 'just' -WingetId 'Casey.Just'
    Ensure-Prereq -Command 'go' -WingetId 'GoLang.Go'

    $Repo = if ($env:DOT_REPO) { $env:DOT_REPO } else { 'Zhaoyikaiii/dot' }
    $DotDir = if ($env:DOT_DIR) {
        $env:DOT_DIR
    } elseif (Test-Path -LiteralPath 'D:\' -PathType Container) {
        'D:\workspace\dot'
    } else {
        Join-Path $HOME 'workspace\dot'
    }
    $InstallDir = Join-Path $env:LOCALAPPDATA 'Programs\dots'

    $ValuesRepo = $env:DOT_VALUES_REPO
    if (-not $ValuesRepo -and $env:DOT_SKIP_BOOTSTRAP -ne '1' -and $env:DOT_NONINTERACTIVE -ne '1') {
        try {
            $ValuesRepo = (Read-Host 'Private dots.values Git URL (SSH, e.g. git@github.com:Zhaoyikaiii/dots.values.git; press Enter to skip)').Trim()
        } catch {
            $ValuesRepo = ''
        }
    }

    if (Test-Path -LiteralPath (Join-Path $DotDir '.git')) {
        git -C $DotDir pull --ff-only
    } else {
        New-Item -ItemType Directory -Force -Path (Split-Path -Parent $DotDir) | Out-Null
        Clone-DotRepo -SlugOrUrl $Repo -Dest $DotDir
    }
    if ($LASTEXITCODE -ne 0) { throw "Could not clone or update $DotDir." }

    New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
    $PreviousCGO = $env:CGO_ENABLED
    $PreviousRepo = $env:DOT_REPO
    Push-Location -LiteralPath $DotDir
    try {
        $env:CGO_ENABLED = '0'
        go build -o "$InstallDir\dots.exe" ./cmd/dots
        if ($LASTEXITCODE -ne 0) { throw 'Failed to build dots.exe.' }
        $env:CGO_ENABLED = $PreviousCGO

        foreach ($scope in 'User', 'Process') {
            $path = [Environment]::GetEnvironmentVariable('Path', $scope)
            $entries = $path -split ';' | ForEach-Object {
                [Environment]::ExpandEnvironmentVariables($_.Trim().Trim('"')).TrimEnd('\', '/')
            }
            if ($entries -notcontains $InstallDir) {
                $updated = if ($path) { $path.TrimEnd(';') + ';' + $InstallDir } else { $InstallDir }
                [Environment]::SetEnvironmentVariable('Path', $updated, $scope)
            }
        }
        Write-Host "Installed $InstallDir\dots.exe"

        if ($env:DOT_SKIP_BOOTSTRAP -ne '1') {
            # The CLI expects a local path in DOT_REPO, not the installer slug.
            $env:DOT_REPO = $PWD.Path
            $bootstrapArgs = @('bootstrap')
            if ($ValuesRepo) {
                $bootstrapArgs += @('--values-repo', $ValuesRepo)
            }
            & "$InstallDir\dots.exe" @bootstrapArgs
            if ($LASTEXITCODE -ne 0) { throw 'dots bootstrap failed.' }
        }
    } finally {
        $env:CGO_ENABLED = $PreviousCGO
        $env:DOT_REPO = $PreviousRepo
        Pop-Location
    }
}
