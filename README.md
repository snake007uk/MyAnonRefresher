# MyAnonRefresher

### Prerequisites

Before running the project, ensure you have the following installed:

- **Go**: Version 1.20 or higher
- **Cron**: For scheduling tasks
- **Internet Access**: Required for external IP checks

### Configuration

You must create a `config.yaml` file in the `/config` directory (or change the code to point to where the `config.yaml` file will be stored).

Your YAML file should look like this:

```yaml
mam_id: "your_mam_id"
```

### Customizing Paths

To configure the code before building/running (only needed if you want to change the location of the cache file and config file), update the following constants within main.go:
Change (within main.go)

	CFG_DIR     = "/config"
	STATE_DIR   = "/tmp"


* CFG_DIR This is where the code will look for your config.yaml 
* STATE_DIR is where the code will store the IP address hash that is generated.



### Log File

The log file is stored at `/tmp/app.log`. This path is defined in `Logging/logging.go`. It is recommended to leave this configuration unchanged as it ensures efficient log management. The log file automatically rotates based on the following settings:

- **Maximum size**: 5 MB
- **Maximum backups**: 2
- **Retention period**: 7 days

These settings help prevent excessive disk usage while maintaining a history of recent logs. If needed, you can modify these parameters in the `Logging/logging.go` file.

### Building the Binary 

1. Navigate to the `MyAnonRefresher` directory.
2. Run the following command to build the code into a binary:

    ```bash
    go build -o myanonrefresher main.go
    ```

   This will create a binary file named `myanonrefresher` in the directory.

3. Move the binary to your desired location and set execute permissions:

    ```bash
    chmod +x myanonrefresher
    ```

---

### Running Without Building

You can also run the code directly without building a binary. Navigate to the `MyAnonRefresher` directory and execute:

```bash
go run main.go
```

### Scheduling with Cron

1. Open the crontab editor:
    ```bash
    crontab -e
    ```

2. Add the following line to the crontab file:
    ```bash
    */2 * * * * /tmp/myanonrefresher
    ```

   Replace `/tmp/myanonrefresher` with the full path to your binary if it is stored elsewhere.

3. Save and exit the editor.

This will schedule the binary to execute every 2 hours. You can adjust the timing by modifying the cron expression.
