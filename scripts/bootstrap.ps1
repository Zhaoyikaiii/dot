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

    function Test-TcpPort {
        param([string]$HostAddr, [int]$Port, [int]$TimeoutMs = 300)
        $client = [System.Net.Sockets.TcpClient]::new()
        try {
            $task = $client.ConnectAsync($HostAddr, $Port)
            return $task.Wait($TimeoutMs) -and $client.Connected
        } catch {
            return $false
        } finally {
            $client.Dispose()
        }
    }

    function Ensure-BootstrapProxy {
        if ($env:HTTPS_PROXY -or $env:HTTP_PROXY) { return }
        try {
            $null = Invoke-WebRequest -UseBasicParsing -Method Head -Uri 'https://github.com' -TimeoutSec 3
            return
        } catch {}

        $hosts = [System.Collections.Generic.List[string]]::new()
        $hosts.Add('127.0.0.1')
        try {
            $gw = (Get-NetRoute -DestinationPrefix '0.0.0.0/0' -ErrorAction SilentlyContinue |
                Sort-Object RouteMetric, InterfaceMetric | Select-Object -First 1 -ExpandProperty NextHop)
            if ($gw -and $gw -ne '0.0.0.0' -and -not $hosts.Contains($gw)) { $hosts.Add($gw) }
        } catch {}

        foreach ($h in $hosts) {
            foreach ($p in 7897, 7890, 1082, 6152, 10808, 10809) {
                if (Test-TcpPort -HostAddr $h -Port $p) {
                    $url = "http://${h}:${p}"
                    $env:HTTP_PROXY = $url
                    $env:HTTPS_PROXY = $url
                    Write-Host "Detected proxy: $url"
                    return
                }
            }
        }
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

    function Test-GitHubSSH {
        if (-not (Get-Command ssh -CommandType Application -ErrorAction SilentlyContinue)) {
            return $false
        }
        $out = (& ssh -T -o BatchMode=yes -o StrictHostKeyChecking=accept-new -o ConnectTimeout=8 git@github.com 2>&1) -join "`n"
        return $out -match 'successfully authenticated'
    }

    function Ensure-GitHubSSH {
        if (Test-GitHubSSH) {
            Write-Host 'GitHub SSH authentication verified.'
            return $true
        }
        if ($env:DOT_NONINTERACTIVE -eq '1' -or -not (Get-Command ssh-keygen -CommandType Application -ErrorAction SilentlyContinue)) {
            return $false
        }

        $sshDir = Join-Path $HOME '.ssh'
        $keyPath = Join-Path $sshDir 'id_ed25519'
        $pubPath = "$keyPath.pub"
        New-Item -ItemType Directory -Force -Path $sshDir | Out-Null
        if (-not (Test-Path -LiteralPath $pubPath)) {
            Write-Host "Generating new SSH key at $keyPath..."
            & ssh-keygen -t ed25519 -f $keyPath -N '""' -C "$env:USERNAME@$env:COMPUTERNAME"
            if ($LASTEXITCODE -ne 0) { return $false }
        }

        $pubKey = (Get-Content -Raw -LiteralPath $pubPath).Trim()
        try { Set-Clipboard -Value $pubKey } catch {}

        Write-Host ''
        Write-Host '=== GitHub SSH Key Setup ==='
        Write-Host 'Your public key (copied to clipboard if supported):'
        Write-Host $pubKey
        Write-Host ''
        Write-Host 'Add it at: https://github.com/settings/ssh/new'

        while ($true) {
            try {
                $reply = (Read-Host "Press Enter after adding the key to GitHub (or type 'skip' to continue without SSH)").Trim()
            } catch {
                return $false
            }
            if ($reply -match '^(skip|s|none)$') { return $false }
            if (Test-GitHubSSH) {
                Write-Host 'GitHub SSH authentication verified.'
                return $true
            }
            Write-Warning 'GitHub SSH check failed. Verify the key was added, then press Enter to retry or type skip.'
        }
    }

    function Read-RepoSelection {
        param([string]$Label, [string]$EnvVal, [string]$DefaultUrl)
        if ($EnvVal -match '^(skip|none)$') { return '' }
        if ($EnvVal) { return $EnvVal }
        if ($env:DOT_SKIP_BOOTSTRAP -eq '1') { return '' }
        if ($env:DOT_NONINTERACTIVE -eq '1') { return $DefaultUrl }
        try {
            $inputVal = (Read-Host "$Label [$DefaultUrl] (Enter for default, 'skip' to skip)").Trim()
            if (-not $inputVal) { return $DefaultUrl }
            if ($inputVal -match '^(skip|none)$') { return '' }
            return $inputVal
        } catch {
            return $DefaultUrl
        }
    }

    function Clone-DotRepo {
        param([string]$SlugOrUrl, [string]$Dest)
        if ($SlugOrUrl -match '^(git@|ssh://|https?://)') {
            git clone $SlugOrUrl $Dest
            return
        }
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

    function Get-GitHubSlug {
        param([string]$Raw)
        if ($Raw -match '^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$') { return $Raw }
        if ($Raw -match 'github\.com[:/]([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+?)(\.git)?$') { return $Matches[1] }
        return ''
    }

    function Install-ReleaseBinary {
        param([string]$Slug, [string]$InstallDir)
        if (-not $Slug -or $env:DOT_BUILD_FROM_SOURCE -eq '1') { return $false }

        $arch = switch ([System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString().ToLowerInvariant()) {
            'arm64' { 'arm64' }
            default { 'amd64' }
        }
        $headers = @{ 'User-Agent' = 'dots-bootstrap' }
        $apiUrl = if ($env:DOT_VERSION) {
            "https://api.github.com/repos/$Slug/releases/tags/$($env:DOT_VERSION)"
        } else {
            "https://api.github.com/repos/$Slug/releases/latest"
        }

        try {
            $release = Invoke-RestMethod -Uri $apiUrl -Headers $headers -TimeoutSec 15
            $tag = $release.tag_name
            if (-not $tag) { return $false }
            $assetName = "dots-$tag-windows-$arch.zip"
            $asset = $release.assets | Where-Object { $_.name -eq $assetName } | Select-Object -First 1
            if (-not $asset) { return $false }
            $sumsAsset = $release.assets | Where-Object { $_.name -eq 'SHA256SUMS' } | Select-Object -First 1

            $tmp = Join-Path $env:TEMP ('dots-release-' + [guid]::NewGuid().ToString('N'))
            New-Item -ItemType Directory -Force -Path $tmp | Out-Null
            try {
                $zipPath = Join-Path $tmp $assetName
                Write-Host "Downloading prebuilt $assetName..."
                Invoke-WebRequest -UseBasicParsing -Uri $asset.browser_download_url -OutFile $zipPath -Headers $headers -TimeoutSec 60
                if ($sumsAsset) {
                    $sumsText = (Invoke-WebRequest -UseBasicParsing -Uri $sumsAsset.browser_download_url -Headers $headers -TimeoutSec 15).Content
                    $expected = ($sumsText -split "`r?`n" | Where-Object { $_ -match "\s+\*?$([regex]::Escape($assetName))$" } | Select-Object -First 1)
                    if ($expected) {
                        $wantHash = ($expected.Trim() -split '\s+')[0].ToLowerInvariant()
                        $gotHash = (Get-FileHash -Algorithm SHA256 -LiteralPath $zipPath).Hash.ToLowerInvariant()
                        if ($gotHash -ne $wantHash) {
                            throw "SHA256 mismatch for $assetName (expected $wantHash, got $gotHash)"
                        }
                    }
                }
                Expand-Archive -LiteralPath $zipPath -DestinationPath $tmp -Force
                $binPath = Join-Path $tmp 'dots.exe'
                if (-not (Test-Path -LiteralPath $binPath)) { return $false }
                Copy-Item -LiteralPath $binPath -Destination (Join-Path $InstallDir 'dots.exe') -Force
                Write-Host "Installed prebuilt dots $tag ($arch) to $InstallDir\dots.exe"
                return $true
            } finally {
                Remove-Item -Recurse -Force -LiteralPath $tmp -ErrorAction SilentlyContinue
            }
        } catch {
            Write-Warning "Prebuilt release download unavailable ($($_.Exception.Message)); falling back to building from source."
            return $false
        }
    }

    Sync-ProcessPath
    Ensure-BootstrapProxy
    Ensure-Prereq -Command 'git' -WingetId 'Git.Git'

    $Repo = if ($env:DOT_REPO) { $env:DOT_REPO } else { 'Zhaoyikaiii/dot' }
    $DotDir = if ($env:DOT_DIR) {
        $env:DOT_DIR
    } elseif (Test-Path -LiteralPath 'D:\' -PathType Container) {
        'D:\workspace\dot'
    } else {
        Join-Path $HOME 'workspace\dot'
    }
    $InstallDir = Join-Path $env:LOCALAPPDATA 'Programs\dots'

    $RulesRepo = Read-RepoSelection -Label 'Agent rules Git URL' -EnvVal $env:DOT_RULES_REPO -DefaultUrl 'git@github.com:Zhaoyikaiii/dots.rules.git'
    $ValuesRepo = Read-RepoSelection -Label 'Private dots.values Git URL' -EnvVal $env:DOT_VALUES_REPO -DefaultUrl 'git@github.com:Zhaoyikaiii/dots.values.git'

    if ($RulesRepo -or $ValuesRepo -or $Repo -notmatch '^https?://') {
        [void](Ensure-GitHubSSH)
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
    $PreviousGoProxy = $env:GOPROXY
    Push-Location -LiteralPath $DotDir
    try {
        $slug = Get-GitHubSlug -Raw $Repo
        $installedFromRelease = Install-ReleaseBinary -Slug $slug -InstallDir $InstallDir
        if (-not $installedFromRelease) {
            Ensure-Prereq -Command 'go' -WingetId 'GoLang.Go'
            $env:CGO_ENABLED = '0'
            if (-not $env:GOPROXY) { $env:GOPROXY = 'https://proxy.golang.org,https://goproxy.cn,direct' }
            go build -o "$InstallDir\dots.exe" ./cmd/dots
            if ($LASTEXITCODE -ne 0) { throw 'Failed to build dots.exe.' }
            $env:CGO_ENABLED = $PreviousCGO
            Write-Host "Built and installed $InstallDir\dots.exe"
        }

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

        if ($env:DOT_SKIP_BOOTSTRAP -ne '1') {
            # The CLI expects a local path in DOT_REPO, not the installer slug.
            $env:DOT_REPO = $PWD.Path
            $bootstrapArgs = @('bootstrap')
            if ($RulesRepo) {
                $bootstrapArgs += @('--rules-repo', $RulesRepo)
            }
            if ($ValuesRepo) {
                $bootstrapArgs += @('--values-repo', $ValuesRepo)
            }
            & "$InstallDir\dots.exe" @bootstrapArgs
            if ($LASTEXITCODE -ne 0) { throw 'dots bootstrap failed.' }
        }
    } finally {
        $env:CGO_ENABLED = $PreviousCGO
        $env:DOT_REPO = $PreviousRepo
        $env:GOPROXY = $PreviousGoProxy
        Pop-Location
    }
}
