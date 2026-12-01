package common

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
)

func ServiceArguments(arguments []string, secretsPath string) ([]string, map[string]string, error) {
	var result []string
	secrets := make(map[string]string)
	for index := 0; index < len(arguments); index++ {
		argument := arguments[index]
		switch argument {
		case "install", "start", "stop", "uninstall", "restart":
			continue
		}
		parts := strings.SplitN(strings.TrimLeft(argument, "-"), "=", 2)
		name := parts[0]
		if strings.HasPrefix(argument, "-") && serviceCredential(name) {
			value := ""
			if len(parts) == 2 {
				value = parts[1]
			} else {
				if index+1 >= len(arguments) {
					return nil, nil, fmt.Errorf("missing value for %s", name)
				}
				index++
				value = arguments[index]
			}
			secrets[name] = value
			continue
		}
		if strings.HasPrefix(argument, "-") && (name == "debug" || name == "service") {
			if len(parts) == 1 && index+1 < len(arguments) && (arguments[index+1] == "true" || arguments[index+1] == "false") {
				index++
			}
			continue
		}
		result = append(result, argument)
	}
	if len(secrets) > 0 {
		if secretsPath == "" {
			return nil, nil, fmt.Errorf("service credentials require a private file path")
		}
		result = append(result, "-service_config="+secretsPath)
	}
	return append(result, "-debug=false"), secrets, nil
}

func serviceCredential(name string) bool {
	return name == "vkey" || name == "password" || name == "proxy"
}

func ApplyServiceSecrets(path string, flags *flag.FlagSet) error {
	contents, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var secrets map[string]string
	if err := json.Unmarshal(contents, &secrets); err != nil {
		return err
	}
	explicit := make(map[string]bool)
	flags.Visit(func(argument *flag.Flag) { explicit[argument.Name] = true })
	for name := range secrets {
		if !serviceCredential(name) || flags.Lookup(name) == nil {
			return fmt.Errorf("unsupported service credential %q", name)
		}
	}
	for name, value := range secrets {
		if !explicit[name] {
			if err := flags.Set(name, value); err != nil {
				return err
			}
		}
	}
	return nil
}
