@echo off
setlocal EnableExtensions

cd /d "%~dp0"

rem Pure-Go build script. Runtime has zero external module dependencies.
rem Go discovery: prefer PATH; fall back to GOROOT environment variable if set.
rem Optional env vars:
rem   GOROOT   = Go installation root (used only when go.exe is not already in PATH)
rem   GOARCH   = amd64 (default) or 386
rem   VERSION  = version string injected into app info (defaults to git tag or "dev")
where go >nul 2>nul
if errorlevel 1 (
    if not "%GOROOT%"=="" (
        if exist "%GOROOT%\bin\go.exe" (
            set "PATH=%GOROOT%\bin;%PATH%"
        ) else (
            echo [ERROR] go.exe not found under GOROOT "%GOROOT%". Please add the Go bin directory to PATH.
            exit /b 1
        )
    ) else (
        echo [ERROR] Go toolchain not found in PATH. Install Go 1.22+ or set GOROOT to your Go installation.
        exit /b 1
    )
)

if "%GOARCH%"=="" set "GOARCH=amd64"

if "%VERSION%"=="" (
    for /f "delims=" %%v in ('git describe --tags 2^>nul') do set "VERSION=%%v"
)
if "%VERSION%"=="" set "VERSION=dev"
if /i "%VERSION:~0,1%"=="v" set "VERSION=%VERSION:~1%"
set "FILE_VER=0.0.0.0"
for /f "tokens=1-3 delims=.-+" %%a in ("%VERSION%") do (
    echo %%a| findstr /r "^[0-9][0-9]*$" >nul && echo %%b| findstr /r "^[0-9][0-9]*$" >nul && echo %%c| findstr /r "^[0-9][0-9]*$" >nul && set "FILE_VER=%%a.%%b.%%c.0"
)

echo [1/5] Generating app icons and Windows resources (.syso)...
set "CGO_ENABLED=0"
set "GOPROXY=off"
go generate ./cmd/ntfy-tray
if not errorlevel 1 goto resources_done
echo [INFO] Build tool not cached locally, fetching go-winres online...
set "GOPROXY=https://proxy.golang.org,direct"
go generate ./cmd/ntfy-tray
if errorlevel 1 (
    echo [ERROR] Resource generation failed. Check network access to proxy.golang.org.
    exit /b 1
)
set "GOPROXY=off"

:resources_done
echo [2/5] Embedding file version %FILE_VER% for GOARCH=%GOARCH%...
go run -C tools github.com/tc-hib/go-winres make --in ../winres/winres.json --out ../cmd/ntfy-tray/rsrc --arch "%GOARCH%" --file-version "%FILE_VER%" --product-version "%FILE_VER%"
if errorlevel 1 (
    echo [ERROR] Failed to embed version resources.
    exit /b 1
)

echo [3/5] Running go vet and unit tests...
go vet -unsafeptr=false ./...
if errorlevel 1 exit /b 1
go test -count=1 ./...
if errorlevel 1 exit /b 1

if not exist "dist" mkdir "dist"
echo [4/5] Building Windows GUI executable (dist\ntfy-tray.exe, GOARCH=%GOARCH%, version=%VERSION%)...
go build -trimpath -ldflags "-s -w -H windowsgui -buildid= -X github.com/MasoFod/ntfy-tray/internal/core.Version=%VERSION%" -o dist\ntfy-tray.exe ./cmd/ntfy-tray
if errorlevel 1 exit /b 1

echo [5/5] Build succeeded (icons, manifest and version info embedded).
for %%F in ("%~dp0dist\ntfy-tray.exe") do echo Output: %%~fF (%%~zF bytes, %GOARCH%, %VERSION%)
