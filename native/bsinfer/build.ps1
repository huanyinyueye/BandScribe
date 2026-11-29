param([string]$Config = "Release")
$ErrorActionPreference = "Stop"
$root = (Resolve-Path "$PSScriptRoot\..\..").Path
$cache = Join-Path $root ".cache\onnx\nuget-1.24.4"
New-Item -ItemType Directory -Force $cache | Out-Null

function Get-Package($name, $version, $hash, $directory, $requiredFile) {
    $archive = Join-Path $cache "$directory.zip"
    if (!(Test-Path -LiteralPath $archive)) {
        $download = "$archive.part"
        curl.exe --fail --silent --show-error --location --retry 3 `
            "https://api.nuget.org/v3-flatcontainer/$name/$version/$name.$version.nupkg" -o $download
        if ($LASTEXITCODE) { throw "download failed for $name $version" }
        if ((Get-FileHash -LiteralPath $download).Hash -ne $hash) { throw "invalid hash for $name $version" }
        Move-Item -LiteralPath $download -Destination $archive
    }
    if ((Get-FileHash -LiteralPath $archive).Hash -ne $hash) { throw "invalid cached hash for $name $version" }
    $destination = Join-Path $cache $directory
    if (!(Test-Path -LiteralPath (Join-Path $destination $requiredFile))) {
        Expand-Archive -LiteralPath $archive -DestinationPath $destination -Force
    }
    return $destination
}

$ort = Get-Package "microsoft.ml.onnxruntime.directml" "1.24.4" `
    "57E9F11B73437BEF7A309496135D4C1F96B1A8E9DDBA60013FA27BFC1D788681" "ort" `
    "runtimes\win-x64\native\onnxruntime.dll"
$dml = Get-Package "microsoft.ai.directml" "1.15.4" `
    "4E7CB7DDCE8CF837A7A75DC029209B520CA0101470FCDF275C1F49736A3615B9" "dml" `
    "bin\x64-win\DirectML.dll"

$build = Join-Path $root ".cache\bsinfer-build"
$ortBin = Join-Path $ort "runtimes\win-x64\native"
cmake -S $PSScriptRoot -B $build -A x64 "-DORT_INCLUDE=$ort\build\native\include" `
    "-DORT_LIBRARY=$ortBin\onnxruntime.lib" "-DDML_INCLUDE=$dml\include"
if ($LASTEXITCODE) { throw "bsinfer configure failed" }
cmake --build $build --config $Config --parallel
if ($LASTEXITCODE) { throw "bsinfer build failed" }

$bin = Join-Path $root "bin"
New-Item -ItemType Directory -Force $bin | Out-Null
Copy-Item -LiteralPath "$build\$Config\bsinfer.dll", "$ortBin\onnxruntime.dll", `
    "$ortBin\onnxruntime_providers_shared.dll", "$dml\bin\x64-win\DirectML.dll" -Destination $bin -Force
Copy-Item -LiteralPath "$ort\LICENSE" -Destination "$bin\onnxruntime-LICENSE.txt" -Force
Copy-Item -LiteralPath "$ort\ThirdPartyNotices.txt" -Destination "$bin\onnxruntime-ThirdPartyNotices.txt" -Force
Copy-Item -LiteralPath "$dml\LICENSE.txt" -Destination "$bin\DirectML-LICENSE.txt" -Force
Copy-Item -LiteralPath "$dml\ThirdPartyNotices.txt" -Destination "$bin\DirectML-ThirdPartyNotices.txt" -Force
